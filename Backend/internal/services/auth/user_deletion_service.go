package auth

import (
	"Backend/domain/repository"
	"Backend/internal/logsafe"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/services/shared"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"time"
)

// WithdrawalRetentionMonths は退会日から物理削除までの月数。
// 退会ボタンを押した瞬間には消さない。再計算の控えもスコア本体と同じ日に消す（SOCAIAGENT-633）。
const WithdrawalRetentionMonths = 12

// WithdrawalPurgeAfter は退会日時から物理削除する日時を返す。
func WithdrawalPurgeAfter(withdrawnAt time.Time) time.Time {
	return withdrawnAt.UTC().AddDate(0, WithdrawalRetentionMonths, 0)
}

// ObjectDeleter は S3 等のオブジェクト削除インターフェース。
type ObjectDeleter interface {
	DeleteObject(ctx context.Context, key string) error
}

// TrainingDataDeleter は、採点モデルの学習用に書き出し済みのデータ（S3）から、1人ぶんを消す（#2168）。
// 実装は scorerexport.Sweeper。消した数と、subject を伏せたエラーを返す。
type TrainingDataDeleter interface {
	DeleteUser(ctx context.Context, userID uint) (int, error)
}

// auditRecorder は循環 import を避けるための最小監査インターフェース。
type auditRecorder interface {
	Record(actorEmail, action, targetType string, targetID uint, metadata map[string]any)
}

// UserDeletionActor は削除実行者（本人 / 管理者 / 期限切れゲストの掃除）。
type UserDeletionActor struct {
	Kind  string // self | admin | guest_expired
	Email string
}

// actorKindGuestExpired は、使われなくなったゲストを掃除ジョブが退会させるときの実行者 (SOCAIAGENT-689)。
const actorKindGuestExpired = "guest_expired"

// StaleGuestAfter は、リフレッシュトークンの最終発行からゲストを掃除するまでの期間 (SOCAIAGENT-689)。
const StaleGuestAfter = 7 * 24 * time.Hour

// staleGuestBatchLimit は1回の掃除で退会させるゲストの上限。退会ごとに RAG への同期が走るので、1回の実行を短く保つ。
// 残りは翌日の実行で消す。
const staleGuestBatchLimit = 500

// UserDeletionService は退会（論理）と猶予後の物理パージを担当する。
type UserDeletionService struct {
	repo             repository.UserWithdrawalRepository
	object           ObjectDeleter
	audit            auditRecorder
	scoutIndexSyncer ScoutIndexSyncer
	trainingData     TrainingDataDeleter
}

func NewUserDeletionService(repo repository.UserWithdrawalRepository, object ObjectDeleter, audit auditRecorder) *UserDeletionService {
	return &UserDeletionService{repo: repo, object: object, audit: audit}
}

// SetScoutIndexSyncer は退会時にスカウト検索インデックスを同期する処理を注入する（#1094）。
// 未設定なら同期しない（RAG未設定環境でも退会は成功する）。
func (s *UserDeletionService) SetScoutIndexSyncer(syncer ScoutIndexSyncer) {
	s.scoutIndexSyncer = syncer
}

// SetTrainingDataDeleter は、パージのときに学習用に書き出し済みのデータを消す処理を注入する（#2168）。
// 未設定（書き出しの設定が無い環境）なら消さない。書き出しの設定が無ければ書き出しも動かないので、消すものも無い。
// 設定があってここで消し損ねたものは、書き出しのたびと定期実行の Sweep（cmd/training-export）が消す。
func (s *UserDeletionService) SetTrainingDataDeleter(d TrainingDataDeleter) {
	s.trainingData = d
}

var (
	// ErrAlreadyWithdrawn は repository.ErrAlreadyWithdrawn と同じ値。errors.Is / == どちらでも判定できる。
	ErrAlreadyWithdrawn = repository.ErrAlreadyWithdrawn
	ErrAccountWithdrawn = errors.New("account has been withdrawn")
	// ErrUserJWTRevoked はパスワード再設定などで個別失効された JWT であることを表す。
	ErrUserJWTRevoked = errors.New("user jwt revoked")
)

// UserAccessGuard は退会済みユーザーの API 利用を遮断するためのインターフェース。
type UserAccessGuard interface {
	EnsureActiveUser(userID uint) error
	EnsureUserJWTNotRevoked(userID uint, jwtIssuedAt time.Time) error
}

// DeleteUser は退会処理（論理削除）。S3・関連行は残し、閲覧・ログインを不可にする。
func (s *UserDeletionService) DeleteUser(userID uint, actor UserDeletionActor) error {
	now := time.Now().UTC()
	return s.withdraw(userID, actor, now, func(build repository.WithdrawalRecordBuilder) error {
		return s.repo.Withdraw(userID, now, build)
	})
}

// ExpireStaleGuests は、リフレッシュトークンの最終発行から StaleGuestAfter 使われていないゲストを、
// 退会と同じ経路で論理退会させる (SOCAIAGENT-689)。データは通常の退会と同じく WithdrawalRetentionMonths
// (12か月)残し、その後 PurgeExpiredWithdrawals が物理削除する（2026-11-22 オーナー決定）。
// 一覧のあとで本登録・利用されたゲストは、退会のトランザクションの中で確かめ直して飛ばす。退会させた件数を返す。
func (s *UserDeletionService) ExpireStaleGuests(ctx context.Context, now time.Time) (int, error) {
	if s.repo == nil {
		return 0, errors.New("database not configured")
	}
	now = now.UTC()
	cutoff := now.Add(-StaleGuestAfter)
	ids, err := s.repo.ListStaleGuestIDs(ctx, cutoff, staleGuestBatchLimit)
	if err != nil {
		return 0, err
	}
	expired := 0
	for _, id := range ids {
		err := s.withdraw(id, UserDeletionActor{Kind: actorKindGuestExpired}, now, func(build repository.WithdrawalRecordBuilder) error {
			return s.repo.WithdrawStaleGuest(ctx, id, cutoff, now, build)
		})
		if errors.Is(err, ErrAlreadyWithdrawn) || errors.Is(err, repository.ErrNotStaleGuest) {
			continue
		}
		if err != nil {
			// 1件の失敗で全体を止めない。次回の実行で再試行される。
			log.Printf("[UserDeletion] guest expire failed user_id=%d: %v", id, err)
			continue
		}
		expired++
	}
	return expired, nil
}

// withdraw は論理退会の本体。run に退会の記録の作り方を渡して DB の退会を行わせる。
// purge_after（退会から WithdrawalRetentionMonths 後）を過ぎると PurgeExpiredWithdrawals が物理削除する。
func (s *UserDeletionService) withdraw(userID uint, actor UserDeletionActor, now time.Time, run func(repository.WithdrawalRecordBuilder) error) error {
	if s.repo == nil {
		return errors.New("database not configured")
	}
	purgeAfter := WithdrawalPurgeAfter(now)

	var email string
	var keyCount int

	err := run(func(user *models.User, rawObjectKeys []string) models.WithdrawnUser {
		email = user.Email
		keys := normalizeObjectKeys(rawObjectKeys)
		keyCount = len(keys)
		keysJSON, _ := json.Marshal(keys)

		reason := "self"
		actorEmail := email
		switch actor.Kind {
		case "admin":
			reason = "admin"
			if actor.Email != "" {
				actorEmail = actor.Email
			}
		case actorKindGuestExpired:
			reason = actorKindGuestExpired
			actorEmail = "system"
		}

		return models.WithdrawnUser{
			UserID:       userID,
			EmailHash:    hashEmail(email),
			EmailMasked:  maskEmail(email),
			Reason:       reason,
			ActorEmail:   actorEmail,
			S3ObjectKeys: string(keysJSON),
			WithdrawnAt:  now,
			PurgeAfter:   purgeAfter,
		}
	})
	if err != nil {
		return err
	}

	action := "user.self_withdraw"
	actorEmail := email
	switch actor.Kind {
	case "admin":
		action = "user.admin_withdraw"
		if actor.Email != "" {
			actorEmail = actor.Email
		}
	case actorKindGuestExpired:
		action = "user.guest_expire"
		actorEmail = "system"
	}
	if s.audit != nil {
		s.audit.Record(actorEmail, action, "user", userID, map[string]any{
			"deleted_user_email_masked": maskEmail(email),
			"purge_after":               purgeAfter.Format(time.RFC3339),
			"s3_object_count":           keyCount,
			"retention_months":          WithdrawalRetentionMonths,
		})
	}

	// 退会後もスカウト検索のベクトルが残り続けないよう削除する（#1094）。
	// 退会済みは IsScoutVisible が false を返すため、Sync が削除を行う。
	// RAG障害で退会自体を失敗させたくないので、Sync 側でエラーはログに留める。
	if s.scoutIndexSyncer != nil {
		s.scoutIndexSyncer.Sync(context.Background(), userID)
	}
	return nil
}

// IsUserWithdrawn はユーザーが退会済み（未パージ）かどうかを返す。
func (s *UserDeletionService) IsUserWithdrawn(userID uint) (bool, error) {
	if s.repo == nil {
		return false, errors.New("database not configured")
	}
	user, found, err := s.repo.FindWithdrawalState(userID)
	if err != nil {
		return false, err
	}
	if !found {
		return true, nil // 完全削除済みも閲覧不可
	}
	return user.IsWithdrawn(), nil
}

// EnsureActiveUser はアクティブユーザーでなければエラーを返す（認証ミドルウェア用）。
func (s *UserDeletionService) EnsureActiveUser(userID uint) error {
	withdrawn, err := s.IsUserWithdrawn(userID)
	if err != nil {
		return err
	}
	if withdrawn {
		return ErrAccountWithdrawn
	}
	return nil
}

// EnsureUserJWTNotRevoked はパスワード再設定後に発行された JWT かを DB の失効境界で検証する。
func (s *UserDeletionService) EnsureUserJWTNotRevoked(userID uint, jwtIssuedAt time.Time) error {
	if s.repo == nil {
		return errors.New("database not configured")
	}
	user, found, err := s.repo.FindWithdrawalState(userID)
	if err != nil {
		return err
	}
	if !found {
		return ErrAccountWithdrawn
	}
	if !middleware.UserJWTNotBeforeOK(jwtIssuedAt, user) {
		return ErrUserJWTRevoked
	}
	return nil
}

// PurgeExpiredWithdrawals は PurgeAfter を過ぎた退会ユーザーを物理削除する。
func (s *UserDeletionService) PurgeExpiredWithdrawals(now time.Time) (int, error) {
	if s.repo == nil {
		return 0, errors.New("database not configured")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	due, err := s.repo.ListDueWithdrawals(now)
	if err != nil {
		return 0, err
	}

	purged := 0
	for _, w := range due {
		if err := s.purgeOne(w); err != nil {
			log.Printf("[UserDeletion] purge failed user_id=%d: %v", w.UserID, err)
			continue
		}
		purged++
	}
	return purged, nil
}

// scoutIndexDeleter は退会済みユーザーのベクトルを確実に消すための最小インターフェース。
// ScoutIndexSyncer.Sync は成否を返さないため、リコンサイルではこちらを使う（#1204）。
type scoutIndexDeleter interface {
	EnsureDeleted(ctx context.Context, userID uint) error
}

// ReconcileScoutIndex は退会済み（未パージ）ユーザーのスカウト用ベクトルを消し直す（#1204）。
//
// 退会時の削除は RAG 障害で退会自体を失敗させないためエラーを握りつぶしており、
// ChromaDB が止まっている間に退会したユーザーのベクトルは残ったままになる。
// 検索結果は DB 側で再フィルタされるため情報漏洩は起きないが、
// 個人データが消えない状態が誰にも気づかれずに続く。
//
// 物理パージ（12ヶ月）を待つと窓が広すぎるので、パージと同じ日次ジョブで消し直す。
// 削除は冪等なので、既に消えているユーザーに対して繰り返し呼んでも副作用はない。
//
// 戻り値: (試行件数, 失敗件数, エラー)。エラーは対象の取得に失敗した場合のみ。
func (s *UserDeletionService) ReconcileScoutIndex(ctx context.Context) (int, int, error) {
	if s.repo == nil {
		return 0, 0, errors.New("database not configured")
	}
	deleter, ok := s.scoutIndexSyncer.(scoutIndexDeleter)
	if !ok || deleter == nil {
		// 同期先が未設定の構成（テストやRAG無効時）では何もしない
		return 0, 0, nil
	}

	pending, err := s.repo.ListPendingWithdrawals()
	if err != nil {
		return 0, 0, err
	}

	failed := 0
	for _, w := range pending {
		if err := deleter.EnsureDeleted(ctx, w.UserID); err != nil {
			// 個々の失敗で全体を止めない。次回の実行で再試行される。
			log.Printf("[UserDeletion] scout index reconcile failed user_id=%d: %v", w.UserID, err)
			failed++
		}
	}
	return len(pending), failed, nil
}

func (s *UserDeletionService) purgeOne(w models.WithdrawnUser) error {
	var keys []string
	_ = json.Unmarshal([]byte(w.S3ObjectKeys), &keys)

	if err := s.repo.HardDeleteUser(w.UserID, collectiveAnonymousHash(w.UserID)); err != nil {
		return err
	}

	s3Errs := s.deleteObjectsBestEffort(keys)
	// 学習用に書き出し済みのデータも消す（#2168 の受け入れ条件「退会する → パージが走る → S3 からも消える」）。
	// 面接動画などと同じく DB のコミット後の best-effort で、失敗は監査ログに残す。
	trainingDeleted, trainingErr := s.deleteTrainingData(w.UserID)
	now := time.Now().UTC()
	// 物理削除はもうコミット済みなので、記録に失敗しても成功として扱う（エラーを返すと「削除失敗」と記録され実態とずれる）。
	// purged_at が残らないと次回のパージでもう一度対象になるが、消えたデータを消し直すだけなので害は無い。
	// 失敗はログで分かるようにする（#2001）。
	if err := s.repo.MarkPurged(w.ID, now); err != nil {
		log.Printf("[UserDeletion] purged but failed to record purged_at withdrawn_user_id=%d user_id=%d: %v", w.ID, w.UserID, err)
	}

	if s.audit != nil {
		meta := map[string]any{
			"withdrawn_user_id": w.ID,
			"purge_after":       w.PurgeAfter.Format(time.RFC3339),
			"s3_object_count":   len(keys),
		}
		if len(s3Errs) > 0 {
			meta["s3_errors"] = s3Errs
		}
		if s.trainingData != nil {
			meta["training_data_deleted_files"] = trainingDeleted
		}
		if trainingErr != nil {
			meta["training_data_error"] = trainingErr.Error()
		}
		s.audit.Record("system", "user.purge", "user", w.UserID, meta)
	}
	return nil
}

// deleteTrainingData は、学習用に書き出し済みのデータから1人ぶんを消す。未設定なら何もしない。
func (s *UserDeletionService) deleteTrainingData(userID uint) (int, error) {
	if s.trainingData == nil {
		return 0, nil
	}
	n, err := s.trainingData.DeleteUser(context.Background(), userID)
	if err != nil {
		log.Printf("[UserDeletion] training data delete failed user_id=%d: %v", userID, err)
	}
	return n, err
}

func (s *UserDeletionService) deleteObjectsBestEffort(keys []string) []string {
	if len(keys) == 0 {
		return nil
	}
	var errs []string
	ctx := context.Background()
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if s.object != nil {
			if err := s.object.DeleteObject(ctx, key); err != nil {
				log.Printf("[UserDeletion] s3 delete failed key=%s: %v", key, err)
				errs = append(errs, fmt.Sprintf("%s: %v", key, err))
			}
			continue
		}
		if strings.HasPrefix(key, "/") || strings.Contains(key, string(os.PathSeparator)) {
			if err := os.Remove(key); err != nil && !os.IsNotExist(err) {
				errs = append(errs, fmt.Sprintf("%s: %v", key, err))
			}
		}
	}
	return errs
}

// normalizeObjectKeys は、保存されている保存先の文字列から、S3 のキー(または手元のパス)を取り出す。
// S3 の URI はバケットを除いたキーにし、空と重複は除く。並びは安定させる(昇順)。
func normalizeObjectKeys(raw []string) []string {
	seen := map[string]struct{}{}
	for _, r := range raw {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if _, key, ok := shared.ParseS3URI(r); ok {
			r = key
		}
		if r == "" {
			continue
		}
		seen[r] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func collectiveAnonymousHash(userID uint) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("user:%d:collective", userID)))
	return hex.EncodeToString(h[:])
}

func hashEmail(email string) string {
	normalized := strings.ToLower(strings.TrimSpace(email))
	h := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(h[:])
}

// MaskEmail はログ向けにローカル部を伏せる。登録前でユーザーIDが無いときに使う。
func MaskEmail(email string) string {
	return maskEmail(email)
}

func maskEmail(email string) string {
	return logsafe.MaskEmail(email)
}

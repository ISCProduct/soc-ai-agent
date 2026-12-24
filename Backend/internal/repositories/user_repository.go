package repositories

import (
	"Backend/domain/repository"
	"Backend/internal/models"
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
)

type UserRepository struct {
	db *gorm.DB
}

func NewUserRepository(db *gorm.DB) *UserRepository {
	return &UserRepository{db: db}
}

// CreateUser 新規ユーザー作成（デフォルト組織へ所属）
func (r *UserRepository) CreateUser(user *models.User) error {
	m := new(models.User)
	*m = *user
	if m.OrganizationID == 0 {
		m.OrganizationID = models.DefaultOrganizationID
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(m).Error; err != nil {
			return err
		}
		role := models.OrgRoleMember
		if m.IsAdmin {
			role = models.OrgRoleOwner
		}
		membership := models.OrganizationMembership{
			OrganizationID: m.OrganizationID,
			UserID:         m.ID,
			Role:           role,
		}
		if err := tx.Create(&membership).Error; err != nil {
			return err
		}
		if err := appendTermsConsent(tx, models.TermsSubjectUser, m.ID, m.RegistrationConsent); err != nil {
			return err
		}
		*user = *m
		return nil
	})
}

// GetUserByEmail メールアドレスでユーザー取得
func (r *UserRepository) GetUserByEmail(email string) (*models.User, error) {
	var m models.User
	if err := r.db.Where("email = ?", email).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

// GetUserByID IDでユーザー取得
func (r *UserRepository) GetUserByID(id uint) (*models.User, error) {
	return r.GetUserByIDContext(context.Background(), id)
}

// GetUserByIDContext は ctx の期限・キャンセルで DB 参照を打ち切れる GetUserByID。
func (r *UserRepository) GetUserByIDContext(ctx context.Context, id uint) (*models.User, error) {
	var m models.User
	if err := r.db.WithContext(ctx).First(&m, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

// scopeUsersBySchool は「担当校の在籍者」の絞り込みを1箇所にまとめる（#1675）。
//
// 学校だけで絞ると他学園の学生が混ざる。users.school_id はプロフィールの学校名
// （本人の自己申告）から解決されるため、学校名を他学園の校名に書き替えた学生が
// その学校の一覧に現れてしまう。解決側（SchoolRepository.FindByName）は
// organization_id で絞り、既存の汚染行は migration 000054 で外したが、
// 境界の判定はデータの綺麗さに依存させない。学校の学園と本人の学園の一致を
// クエリ自体で要求する。
//
// 担当校スコープ（EchoAdminSchoolScope）の結果を受けて users を絞る経路は
// すべてここを通す。1つでも素の school_id で絞ると、同じ穴がその経路に残る。
// users を JOIN している呼び出し元でも使えるよう列は users. で修飾する。
func scopeUsersBySchool(q *gorm.DB, schoolID *uint) *gorm.DB {
	if schoolID == nil {
		return q
	}
	return q.Where("users.school_id = ?", *schoolID).
		Where("users.organization_id = (SELECT organization_id FROM schools WHERE id = ?)", *schoolID)
}

// scopeUsersByName は users を JOIN 済みのクエリを、氏名の部分一致で絞る。空文字は絞らない。
// LIKE のワイルドカードは文字どおりに扱う。氏名以外（メール等）は検索対象にしない。
func scopeUsersByName(q *gorm.DB, name string) *gorm.DB {
	if name == "" {
		return q
	}
	return q.Where("users.name LIKE ? ESCAPE '!'", "%"+escapeCompanyNameLike(name)+"%")
}

// ListUsersPaged ページング付きユーザー一覧を取得
// schoolID が非nilの場合は個別校で絞り込む。
func (r *UserRepository) ListUsersPaged(limit, offset int, query string, schoolID *uint) ([]models.User, int64, error) {
	var ms []models.User
	var total int64

	q := r.db.Model(&models.User{}).Where("withdrawn_at IS NULL")
	if query != "" {
		like := "%" + query + "%"
		q = q.Where("name LIKE ? OR email LIKE ? OR school_name LIKE ?", like, like, like)
	}
	q = scopeUsersBySchool(q, schoolID)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	// 同じ時刻の行もページをまたいでずれないよう、id を第2キーにする（SOCAIAGENT-781）
	err := q.Order("created_at desc, id desc").Limit(limit).Offset(offset).Find(&ms).Error
	if err != nil {
		return nil, 0, err
	}
	return ms, total, nil
}

// dashboardUserStatsJoin はユーザーごとの終了済み練習回数と平均スコアを横に付ける（SOCAIAGENT-955）。
// 平均スコアは管理ダッシュボードの avgScoresJSON と同じ定義にする:
// レポートの scores_json（オブジェクト）の数値の値だけを平均した値を、終了済みセッションごとに出し、ユーザー単位で平均する。
// 数値以外の値（文字列・真偽値・入れ子）は数えず、数値が1つも無いレポートはスコアなしとして平均に入れない。
// LATERAL で絞り込み後のユーザーの分だけ集計し、全ユーザーぶんを先に集計しない。
const dashboardUserStatsJoin = `LEFT JOIN LATERAL (
	SELECT COUNT(*) AS session_count,
		AVG((
			SELECT AVG(CAST(jt.v AS DOUBLE))
			FROM interview_reports r,
				JSON_TABLE(r.scores_json, '$.*' COLUMNS (v JSON PATH '$')) AS jt
			WHERE r.session_id = s.id
				AND JSON_TYPE(jt.v) IN ('INTEGER', 'UNSIGNED INTEGER', 'DOUBLE', 'DECIMAL')
		)) AS avg_score
	FROM interview_sessions s
	WHERE s.user_id = users.id AND s.status = 'finished' AND s.deleted_at IS NULL
) AS dash_stats ON TRUE`

// dashboardUserOrders は並び順ごとの ORDER BY。並び順の文字列を SQL に埋め込まないよう、ここで固定の句に対応づける。
// 同じ値の行がページをまたいでずれないよう、最後に id を付ける。
var dashboardUserOrders = map[repository.DashboardUserSort]string{
	repository.DashboardUserSortRegisteredDesc:   "users.created_at DESC, users.id DESC",
	repository.DashboardUserSortAvgScoreDesc:     "dash_stats.avg_score IS NULL, dash_stats.avg_score DESC, users.id ASC",
	repository.DashboardUserSortAvgScoreAsc:      "dash_stats.avg_score IS NULL, dash_stats.avg_score ASC, users.id ASC",
	repository.DashboardUserSortSessionCountDesc: "dash_stats.session_count DESC, users.id ASC",
}

// ListDashboardUsers は repository.UserRepository の同名メソッドの説明を参照。
func (r *UserRepository) ListDashboardUsers(ctx context.Context, sort repository.DashboardUserSort, limit, offset int, query string, schoolID *uint) ([]models.User, int64, error) {
	order, ok := dashboardUserOrders[sort]
	if !ok {
		return nil, 0, repository.ErrInvalidDashboardUserSort
	}
	base := func() *gorm.DB {
		q := r.db.WithContext(ctx).Model(&models.User{}).Where("users.withdrawn_at IS NULL")
		if query != "" {
			like := "%" + query + "%"
			q = q.Where("users.name LIKE ? OR users.email LIKE ? OR users.school_name LIKE ?", like, like, like)
		}
		return scopeUsersBySchool(q, schoolID)
	}

	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	q := base().Select("users.*")
	if sort != repository.DashboardUserSortRegisteredDesc {
		q = q.Joins(dashboardUserStatsJoin)
	}
	var ms []models.User
	if err := q.Order(order).Limit(limit).Offset(offset).Find(&ms).Error; err != nil {
		return nil, 0, err
	}
	return ms, total, nil
}

// users の更新は、用途ごとに書く列を決めて Updates(map) で書く（SOCAIAGENT-968）。
// 読み込んだ行を丸ごと Save すると、読んでから書くまでの間に別の処理が書いた列を、読んだ時点の値で
// 上書きしてしまう。構造体での Updates はゼロ値（nil・空文字・false）を飛ばすので使わない。
// どのメソッドも学習利用の同意（allow_training_use）は書かない（#2168。SetTrainingUse で履歴と一緒にだけ変える）。

// TouchLastLogin はパスワードでのログインを確定する。パスワードのハッシュが確かめたとき（passwordHash）のまま・
// 未退会の行に限って最終ログイン時刻だけを書く。読んだ後にパスワードが替わった（再設定の確定など）・退会したときは
// false を返す（エラーではない）。呼び出し側は false ならトークンを出さない。
// MySQL は値の変わらない更新を 0 件と数える。同じミリ秒に同時にログインした 2 本目は、最終ログイン時刻も
// updated_at も同じ値になり 0 件になる。0 件のときは同じ条件の行を数え直し、残っていれば確定とする。
func (r *UserRepository) TouchLastLogin(ctx context.Context, userID uint, passwordHash string, at time.Time) (bool, error) {
	if passwordHash == "" {
		return false, nil
	}
	sameLogin := func() *gorm.DB {
		return r.liveUser(ctx, userID).Where("password = ?", passwordHash)
	}
	res := sameLogin().Updates(map[string]any{"last_login_at": at})
	if res.Error != nil || res.RowsAffected > 0 {
		return res.RowsAffected > 0, res.Error
	}
	var n int64
	err := sameLogin().Count(&n).Error
	return n > 0, err
}

// UpdatePasswordHash はパスワードのハッシュを、今のハッシュが oldHash のままの行に限って newHash へ替える。
// 読んだ後にパスワードが変わっていれば書かずに false を返す（エラーではない）。
func (r *UserRepository) UpdatePasswordHash(ctx context.Context, userID uint, oldHash, newHash string) (bool, error) {
	res := r.db.WithContext(ctx).Model(&models.User{}).
		Where("id = ? AND password = ? AND withdrawn_at IS NULL", userID, oldHash).
		Updates(map[string]any{"password": newHash})
	return res.RowsAffected > 0, res.Error
}

// RequireEmailReVerification はメールの確認をやり直させる。認証済みの印を外し、新しいトークンと期限を書く。
// 退会済みの行には書かず false を返す。
func (r *UserRepository) RequireEmailReVerification(ctx context.Context, userID uint, token string, expires time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&models.User{}).
		Where("id = ? AND withdrawn_at IS NULL", userID).
		Updates(map[string]any{
			"email_verified_at":          nil,
			"email_verification_token":   token,
			"email_verification_expires": expires,
		})
	return res.RowsAffected > 0, res.Error
}

// MarkEmailVerified はメールを認証済みにし、トークンを消す。トークンがまだ token のまま・期限内
// （期限が無いか、期限が at より後）の行に限る。期限も SQL の中で見る（CompletePasswordReset と同じ）。
// 読んだ後にトークンが替わった・消えた（退会を含む）・期限が切れたときは書かずに false を返す。
func (r *UserRepository) MarkEmailVerified(ctx context.Context, userID uint, token string, at time.Time) (bool, error) {
	if token == "" {
		return false, nil
	}
	res := r.db.WithContext(ctx).Model(&models.User{}).
		Where("id = ? AND email_verification_token = ? AND (email_verification_expires IS NULL OR email_verification_expires > ?) AND withdrawn_at IS NULL",
			userID, token, at).
		Updates(map[string]any{
			"email_verified_at":          at,
			"email_verification_token":   "",
			"email_verification_expires": nil,
		})
	return res.RowsAffected > 0, res.Error
}

// SetPasswordResetToken はパスワード再設定トークンのハッシュと期限だけを書く。退会済みの行には書かず false を返す。
func (r *UserRepository) SetPasswordResetToken(ctx context.Context, userID uint, tokenHash string, expires time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&models.User{}).
		Where("id = ? AND withdrawn_at IS NULL", userID).
		Updates(map[string]any{
			"password_reset_token_hash": tokenHash,
			"password_reset_expires_at": expires,
		})
	return res.RowsAffected > 0, res.Error
}

// CompletePasswordReset は再設定を確定する。トークンのハッシュが一致し、期限内（expires_at > now）の行に限って、
// パスワードを替え、トークンを消し、それより前に出したトークンを無効にする時刻を書く。
// 使い終わった・期限切れ・別のトークンに替わったときは 0 件になり false を返す（エラーではない）。
func (r *UserRepository) CompletePasswordReset(ctx context.Context, userID uint, tokenHash, newPasswordHash string, now time.Time) (bool, error) {
	if tokenHash == "" {
		return false, nil
	}
	res := r.db.WithContext(ctx).Model(&models.User{}).
		Where("id = ? AND password_reset_token_hash = ? AND password_reset_expires_at > ? AND withdrawn_at IS NULL",
			userID, tokenHash, now).
		Updates(map[string]any{
			"password":                  newPasswordHash,
			"password_reset_token_hash": nil,
			"password_reset_expires_at": nil,
			"admin_token_not_before":    now,
			"user_token_not_before":     now,
		})
	return res.RowsAffected > 0, res.Error
}

// UpdateProfile は本人のプロフィール編集で、changes に入っている列だけを書く。退会済みの行には書かず false を返す。
func (r *UserRepository) UpdateProfile(ctx context.Context, userID uint, changes repository.ProfileChanges) (bool, error) {
	fields := map[string]any{}
	putIfSet(fields, "name", changes.Name)
	putIfSet(fields, "target_level", changes.TargetLevel)
	putIfSet(fields, "school_name", changes.SchoolName)
	putIfSet(fields, "certifications_acquired", changes.CertificationsAcquired)
	putIfSet(fields, "certifications_in_progress", changes.CertificationsInProgress)
	if changes.SetSchoolID {
		fields["school_id"] = changes.SchoolID
	}
	return r.updateLiveUser(ctx, userID, fields)
}

// AdminUpdateUser は管理画面のユーザー編集で、changes に入っている列（権限・ロール・名前・志望区分・学校名）だけを書く。
// 未退会の行に限る。読んだ後に退会した行へ、読んだ時点の is_admin を書き戻さない（退会は is_admin を外す）。
// リクエストに無い列は書かない（その間に別の管理者が外した権限を戻さない）。
// changes.Scope があれば、所属がその値のままの行に限る（SOCAIAGENT-1051）。書けなかったときは、
// 未退会の行が残っていれば所属が変わったとみなして repository.ErrUserScopeChanged を返す。
func (r *UserRepository) AdminUpdateUser(ctx context.Context, userID uint, changes repository.AdminUserChanges) (bool, error) {
	fields := map[string]any{}
	if changes.IsAdmin != nil {
		fields["is_admin"] = *changes.IsAdmin
	}
	putIfSet(fields, "role", changes.Role)
	putIfSet(fields, "name", changes.Name)
	putIfSet(fields, "target_level", changes.TargetLevel)
	putIfSet(fields, "school_name", changes.SchoolName)
	if changes.Scope == nil {
		return r.updateLiveUser(ctx, userID, fields)
	}
	scope := *changes.Scope
	inScope := func() *gorm.DB {
		q := r.liveUser(ctx, userID).Where("organization_id = ?", scope.OrganizationID)
		if scope.SchoolID == nil {
			return q.Where("school_id IS NULL")
		}
		return q.Where("school_id = ?", *scope.SchoolID)
	}
	ok, err := updateRows(inScope, fields)
	if err != nil || ok {
		return ok, err
	}
	// 所属の条件で 0 件。未退会の行が残っていれば、所属が変わった
	var n int64
	if err := r.liveUser(ctx, userID).Count(&n).Error; err != nil {
		return false, err
	}
	if n > 0 {
		return false, repository.ErrUserScopeChanged
	}
	return false, nil
}

func putIfSet(fields map[string]any, column string, v *string) {
	if v != nil {
		fields[column] = *v
	}
}

// updateLiveUser は未退会の行に fields を書き、書けたら true を返す。
// fields が空なら書かず、未退会の行があるかだけを返す（空の UPDATE は 0 件になり、退会と区別できないため）。
// 書いた結果が 0 件のときも、未退会の行があるかを数え直す。MySQL の変更行数は「値が変わった行」の数で
// （DSN に clientFoundRows が無い）、同じ値を同じミリ秒内（updated_at は datetime(3)）に書き直すと 0 になり、
// そのままでは退会と取り違えて 409 にしてしまう。
func (r *UserRepository) updateLiveUser(ctx context.Context, userID uint, fields map[string]any) (bool, error) {
	return updateRows(func() *gorm.DB { return r.liveUser(ctx, userID) }, fields)
}

// updateRows は rows（呼ぶたびに新しいクエリを返す）の行に fields を書き、書けたら true を返す。
// 0 件のときの数え直しは updateLiveUser と同じ（同じ値の書き直しで変更行数が 0 になるため）。
func updateRows(rows func() *gorm.DB, fields map[string]any) (bool, error) {
	if len(fields) > 0 {
		res := rows().Updates(fields)
		if res.Error != nil || res.RowsAffected > 0 {
			return res.RowsAffected > 0, res.Error
		}
	}
	var n int64
	err := rows().Count(&n).Error
	return n > 0, err
}

// liveUser は未退会の userID の行に絞ったクエリを返す。
func (r *UserRepository) liveUser(ctx context.Context, userID uint) *gorm.DB {
	return r.db.WithContext(ctx).Model(&models.User{}).Where("id = ? AND withdrawn_at IS NULL", userID)
}

// PromoteGuestUser はゲストの本登録を、まだゲスト・非管理者・未退会の行に限って書く（SOCAIAGENT-721）。
// 日次掃除が先に退会させると RowsAffected=0 になり、退会済みアカウントを本登録で上書きしない。
// is_admin=false も要求する。読取り後に管理者へ昇格した行へメール・パスワードだけ載せて
// 管理者アカウントを成立させない（部分更新で is_admin を書き戻さなくなったため）。
func (r *UserRepository) PromoteGuestUser(ctx context.Context, user *models.User) (bool, error) {
	db := r.db.WithContext(ctx)
	if user.RegistrationConsent.Terms == "" {
		return promoteGuestUser(db, user)
	}
	var promoted bool
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		promoted, err = promoteGuestUser(tx, user)
		if err != nil || !promoted {
			return err
		}
		return appendTermsConsent(tx, models.TermsSubjectUser, user.ID, user.RegistrationConsent)
	})
	return promoted && err == nil, err
}

func promoteGuestUser(db *gorm.DB, user *models.User) (bool, error) {
	res := db.Model(&models.User{}).
		Where("id = ? AND is_guest = ? AND is_admin = ? AND withdrawn_at IS NULL", user.ID, true, false).
		Updates(map[string]any{
			"email":                      user.Email,
			"password":                   user.Password,
			"name":                       user.Name,
			"is_guest":                   false,
			"target_level":               user.TargetLevel,
			"school_name":                user.SchoolName,
			"school_id":                  user.SchoolID,
			"certifications_acquired":    user.CertificationsAcquired,
			"certifications_in_progress": user.CertificationsInProgress,
			"email_verification_token":   user.EmailVerificationToken,
			"email_verification_expires": user.EmailVerificationExpires,
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// DeleteUser ユーザー削除
func (r *UserRepository) DeleteUser(id uint) error {
	return r.db.Delete(&models.User{}, id).Error
}

// GetUserByVerificationToken メール認証トークンでユーザー取得
func (r *UserRepository) GetUserByVerificationToken(token string) (*models.User, error) {
	var m models.User
	if err := r.db.Where("email_verification_token = ?", token).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

// RenewEmailVerification はメール認証トークンと期限だけを、未認証の行に限って更新する。
// 行を丸ごと保存しないので、他の処理が同時に書いた列(認証済みの印など)を巻き戻さない。
func (r *UserRepository) RenewEmailVerification(ctx context.Context, userID uint, token string, expires time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&models.User{}).
		Where("id = ? AND email_verified_at IS NULL", userID).
		Updates(map[string]any{
			"email_verification_token":   token,
			"email_verification_expires": expires,
		})
	return res.RowsAffected > 0, res.Error
}

// GetUserByPasswordResetTokenHash はパスワード再設定トークンの SHA-256 hex でユーザーを取得する (SOCAIAGENT-693)
func (r *UserRepository) GetUserByPasswordResetTokenHash(ctx context.Context, hash string) (*models.User, error) {
	var m models.User
	if err := r.db.WithContext(ctx).Where("password_reset_token_hash = ?", hash).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

// GetUserByOAuth OAuth情報でユーザー取得
func (r *UserRepository) GetUserByOAuth(provider, oauthID string) (*models.User, error) {
	var m models.User
	if err := r.db.Where("oauth_provider = ? AND oauth_id = ?", provider, oauthID).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

// ListStudentsPaged は生徒のみをページング付きで返す（#1027）。
//
// ListUsersPaged は role / is_guest / is_admin で絞っていないため、
// 管理者やゲストも混ざる。教員向けの生徒一覧ではそれらを除く。
// schoolID が非nilなら担当校で絞る（EchoAdminSchoolScope の結果を渡す）。
func (r *UserRepository) ListStudentsPaged(limit, offset int, query string, schoolID *uint) ([]models.User, int64, error) {
	var ms []models.User
	var total int64

	q := r.db.Model(&models.User{}).
		Where("withdrawn_at IS NULL").
		Where("role = ?", "student").
		Where("is_guest = ?", false).
		Where("is_admin = ?", false)
	if query != "" {
		like := "%" + query + "%"
		q = q.Where("name LIKE ? OR email LIKE ? OR school_name LIKE ?", like, like, like)
	}
	q = scopeUsersBySchool(q, schoolID)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	// id を第2キーにして、同一時刻でもページ境界がずれないようにする。
	if err := q.Order("created_at desc, id desc").Limit(limit).Offset(offset).Find(&ms).Error; err != nil {
		return nil, 0, err
	}
	return ms, total, nil
}

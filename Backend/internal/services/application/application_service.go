package application

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/services/notification"
	"Backend/internal/services/shared"
)

// CollectiveActionRecorder は集合知ログへの書き込み面（#205）。
// FE 呼び出しに頼ると応募経路が漏れるため、応募・選考更新から直接呼ぶ。
type CollectiveActionRecorder interface {
	RecordAction(userID uint, sessionID string, companyID uint, actionType string) error
}

// ScoreSnapshotReader は応募時点のスコアスナップショット用（#203）。
type ScoreSnapshotReader interface {
	FindByUserAndSession(userID uint, sessionID string) ([]models.UserWeightScore, error)
}

// StatusEventRecorder は選考遷移の履歴。失敗しても応募やステータス更新は成功のままにする。
type StatusEventRecorder interface {
	RecordStatusEvent(ctx context.Context, ev *models.ApplicationStatusEvent) error
}

// ApplicationService 応募・選考ステータス管理サービス
type ApplicationService struct {
	appRepo    *repositories.UserApplicationStatusRepository
	matchRepo  repository.UserCompanyMatchRepository
	access     shared.CompanyAccessReader
	notifier   notification.Notifier
	collective CollectiveActionRecorder
	scores     ScoreSnapshotReader
	events     StatusEventRecorder
}

// SetNotifier は選考ステータスの更新を学生へ知らせる通知を設定する（#2033）。
func (s *ApplicationService) SetNotifier(n notification.Notifier) {
	s.notifier = n
}

// SetCollectiveInsight は集合知ログ記録を注入する（オプション）。
func (s *ApplicationService) SetCollectiveInsight(c CollectiveActionRecorder) {
	s.collective = c
}

// SetScoreSnapshotReader は応募時スコアスナップショット取得を注入する（#203）。
func (s *ApplicationService) SetScoreSnapshotReader(r ScoreSnapshotReader) {
	s.scores = r
}

// SetStatusEventRecorder は選考遷移の履歴書き込みを注入する（SOCAIAGENT-673）。
func (s *ApplicationService) SetStatusEventRecorder(r StatusEventRecorder) {
	s.events = r
}

func NewApplicationService(
	appRepo *repositories.UserApplicationStatusRepository,
	matchRepo repository.UserCompanyMatchRepository,
	access shared.CompanyAccessReader,
) *ApplicationService {
	return &ApplicationService{appRepo: appRepo, matchRepo: matchRepo, access: access}
}

// ValidStatuses 有効な選考ステータス一覧（docs/requirements/application-status-transition.md §6）
var ValidStatuses = []string{
	"not_applied",           // 未応募
	"applied",               // 応募済み
	"document_screening",    // 書類選考中
	"document_passed",       // 書類通過
	"interview_scheduled",   // 面接予定
	"interview_in_progress", // 面接中
	"offered",               // 内定
	"accepted",              // 内定承諾（終了状態）
	"withdrawn",             // 辞退（終了状態）
	"rejected",              // 不採用（終了状態）
}

// terminalStatusList 終了状態一覧（順序固定、DBクエリの IN 句にも使う）
var terminalStatusList = []string{"accepted", "withdrawn", "rejected"}

// terminalStatuses 終了状態：原則として通常更新を受け付けない
var terminalStatuses = map[string]bool{
	"accepted":  true,
	"withdrawn": true,
	"rejected":  true,
}

// userAllowedTransitions ユーザーが実行できる遷移（辞退・内定承諾のみ）
var userAllowedTransitions = map[string][]string{
	"applied":               {"withdrawn"},
	"document_screening":    {"withdrawn"},
	"document_passed":       {"withdrawn"},
	"interview_scheduled":   {"withdrawn"},
	"interview_in_progress": {"withdrawn"},
	"offered":               {"accepted", "withdrawn"},
}

// adminAllowedTransitions 管理者が実行できる遷移（ユーザー遷移 + 選考進捗更新）
var adminAllowedTransitions = map[string][]string{
	"not_applied":           {"applied"},
	"applied":               {"document_screening", "rejected", "withdrawn"},
	"document_screening":    {"document_passed", "rejected", "withdrawn"},
	"document_passed":       {"interview_scheduled", "withdrawn"},
	"interview_scheduled":   {"interview_in_progress", "withdrawn"},
	"interview_in_progress": {"offered", "rejected", "withdrawn"},
	"offered":               {"accepted", "withdrawn"},
}

func isValidStatus(status string) bool {
	return slices.Contains(ValidStatuses, status)
}

// normalizeLegacyStatus は旧ステータスを現行コードへ寄せる（#1084）。
func normalizeLegacyStatus(status string) string {
	switch status {
	case "interview":
		return "interview_in_progress"
	case "declined":
		return "withdrawn"
	default:
		return status
	}
}

// CanTransition 現在のステータスから次のステータスへの遷移が許可されているか検証する
func CanTransition(current, next string, isAdmin bool) bool {
	current = normalizeLegacyStatus(current)
	next = normalizeLegacyStatus(next)
	if isAdmin {
		return slices.Contains(adminAllowedTransitions[current], next)
	}
	return slices.Contains(userAllowedTransitions[current], next)
}

// Apply 企業への応募を登録する（#1017）
// match の所有権・企業一致を検証し、進行中の応募が既にある場合のみ重複エラーとする。
// 応募作成とマッチの is_applied 更新は、Repository が同一トランザクションで行う。
func (s *ApplicationService) Apply(userID, companyID, matchID uint) (*models.UserApplicationStatus, error) {
	// match の所有権・企業一致チェック（ToggleFavorite と同じパターン: #924）
	match, err := s.matchRepo.FindByID(matchID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, shared.ErrNotFound
		}
		return nil, fmt.Errorf("マッチデータ取得エラー: %w", err)
	}
	if match.UserID != userID {
		return nil, shared.ErrForbidden
	}
	if match.CompanyID != companyID {
		return nil, fmt.Errorf("match_id と company_id が一致しません")
	}

	m, err := s.appRepo.CreateActive(userID, companyID, matchID, terminalStatusList, s.buildScoreSnapshot(userID, match))
	if err != nil {
		if errors.Is(err, repository.ErrDuplicateActiveApplication) {
			return nil, shared.ErrDuplicateActiveApplication
		}
		return nil, err
	}

	s.recordCollectiveAction(userID, companyID, match.SessionID, "applied")
	s.recordStatusEvent(m.ID, userID, "", "applied", "student")
	return m, nil
}

// collectiveActionForStatus は選考ステータスを集合知の action_type へ写す。
// viewed は一覧閲覧用で応募フロー外。ここは応募・通過・不採用だけ。
func collectiveActionForStatus(status string) (string, bool) {
	switch normalizeLegacyStatus(status) {
	case "applied":
		return "applied", true
	case "document_passed", "offered", "accepted":
		return "passed", true
	case "rejected":
		return "rejected", true
	default:
		return "", false
	}
}

// recordCollectiveAction は集合知ログを best-effort で書く。失敗しても応募本体は成功のまま。
func (s *ApplicationService) recordCollectiveAction(userID, companyID uint, sessionID, actionType string) {
	if s.collective == nil || actionType == "" {
		return
	}
	if err := s.collective.RecordAction(userID, sessionID, companyID, actionType); err != nil {
		log.Printf("[Application] collective insight record failed user=%d company=%d action=%s: %v\n",
			userID, companyID, actionType, err)
	}
}

// buildScoreSnapshot は応募時点の版付き JSON を作る（#203、SOCAIAGENT-673）。
// スコアが取れなくても応募自体は通す（空文字）。マッチ行の総合点と軸別は、その時点の値をコピーする。
func (s *ApplicationService) buildScoreSnapshot(userID uint, match *models.UserCompanyMatch) string {
	categories := map[string]float64{}
	if s.scores != nil && match != nil && match.SessionID != "" {
		rows, err := s.scores.FindByUserAndSession(userID, match.SessionID)
		if err != nil {
			log.Printf("[Application] score snapshot read failed user=%d: %v\n", userID, err)
		} else {
			for _, sc := range rows {
				categories[sc.WeightCategory] = sc.Score
			}
		}
	}
	if len(categories) == 0 {
		categories = nil
	}
	return buildScoreSnapshotDocument(categories, match, time.Now())
}

func (s *ApplicationService) recordStatusEvent(applicationID, userID uint, fromStatus, toStatus, actorRole string) {
	if s.events == nil || applicationID == 0 {
		return
	}
	// 応募サービスはまだリクエストの context を受け取らない。履歴の書き込みだけ先に受け口を揃える。
	err := s.events.RecordStatusEvent(context.Background(), &models.ApplicationStatusEvent{
		ApplicationID: applicationID,
		UserID:        userID,
		FromStatus:    fromStatus,
		ToStatus:      toStatus,
		ActorRole:     actorRole,
	})
	if err != nil {
		log.Printf("[Application] status event failed application=%d user=%d %s->%s role=%s: %v\n",
			applicationID, userID, fromStatus, toStatus, actorRole, err)
	}
}

// UpdateStatus 選考ステータスを更新する
// isAdmin=true の場合は管理者権限の遷移が許可される（コントローラー側でクライアント入力から isAdmin を取らないこと）
func (s *ApplicationService) UpdateStatus(applicationID uint, userID uint, status string, notes *string, isAdmin bool) (*models.UserApplicationStatus, error) {
	role := "student"
	if isAdmin {
		role = "staff"
	}
	return s.updateStatus(applicationID, userID, status, notes, isAdmin, role)
}

func (s *ApplicationService) updateStatus(applicationID uint, userID uint, status string, notes *string, isAdmin bool, actorRole string) (*models.UserApplicationStatus, error) {
	if !isValidStatus(status) {
		return nil, fmt.Errorf("invalid_status: 無効なステータス %s", status)
	}

	app, err := s.findApplication(applicationID)
	if err != nil {
		return nil, err
	}
	if !isAdmin && app.UserID != userID {
		return nil, fmt.Errorf("forbidden: 権限がありません")
	}
	if !isAdmin {
		notes = nil
	}

	current := normalizeLegacyStatus(app.Status)
	if terminalStatuses[current] {
		return nil, fmt.Errorf("application_already_closed: ステータス %s は終了状態のため更新できません", app.Status)
	}
	if !CanTransition(current, status, isAdmin) {
		return nil, fmt.Errorf("invalid_status_transition: %s から %s への遷移は許可されていません", app.Status, status)
	}

	// 読んだときの状態を条件に更新する。確認後に辞退などで状態が変わっていれば上書きしない。
	if err := s.appRepo.UpdateStatus(applicationID, app.Status, status, notes); err != nil {
		if errors.Is(err, repositories.ErrStatusConflict) {
			return nil, fmt.Errorf("application_status_conflict: 他の人が先にステータスを更新しました。画面を再読み込みしてください")
		}
		return nil, fmt.Errorf("ステータス更新エラー: %w", err)
	}
	s.recordStatusEvent(applicationID, app.UserID, current, status, actorRole)

	app.Status = status
	if notes != nil {
		app.Notes = *notes
	}
	// 学校・企業が更新したときだけ学生へ知らせる（学生が自分で変えたときは知らせない）（#2033）
	if isAdmin && s.notifier != nil {
		companyName := app.Company.Name
		if n, ok := notification.ApplicationStatusNotice(app.UserID, app.ID, status, companyName); ok {
			s.notifier.Notify(n)
		}
	}
	if action, ok := collectiveActionForStatus(status); ok {
		sessionID := ""
		if app.MatchID != 0 && s.matchRepo != nil {
			if match, mErr := s.matchRepo.FindByID(app.MatchID); mErr == nil && match != nil {
				sessionID = match.SessionID
			}
		}
		s.recordCollectiveAction(app.UserID, app.CompanyID, sessionID, action)
	}
	return app, nil
}

func (s *ApplicationService) Withdraw(applicationID, userID uint, isAdmin bool) (*models.UserApplicationStatus, error) {
	return s.UpdateStatus(applicationID, userID, "withdrawn", nil, isAdmin)
}

// Accept 内定を承諾する（§10.4）。offered 以外は application_not_offered を返す。
func (s *ApplicationService) Accept(applicationID, userID uint, isAdmin bool) (*models.UserApplicationStatus, error) {
	app, err := s.findApplication(applicationID)
	if err != nil {
		return nil, err
	}
	if !isAdmin && app.UserID != userID {
		return nil, fmt.Errorf("forbidden: 権限がありません")
	}
	if app.Status != "offered" {
		return nil, fmt.Errorf("application_not_offered: 内定状態でないため承諾できません（現在: %s）", app.Status)
	}
	return s.UpdateStatus(applicationID, userID, "accepted", nil, isAdmin)
}

// GetApplicationsByUser ユーザーの応募一覧を取得する
func (s *ApplicationService) GetApplicationsByUser(userID uint) ([]*models.UserApplicationStatus, error) {
	return s.appRepo.FindByUserID(userID)
}

// ListForAdmin 管理者向けに条件を指定して応募一覧を取得する（§10.5）。
// userID/companyID が 0、status が空文字の場合はその条件を絞り込まない。
// schoolID は担当校を持つ管理者(先生)向けの絞り込み。nil は絞り込みなし(プラットフォーム管理者)。
func (s *ApplicationService) ListForAdmin(userID, companyID uint, status string, schoolID *uint, limit, offset int) ([]*models.UserApplicationStatus, int64, error) {
	return s.appRepo.FindAll(userID, companyID, status, schoolID, limit, offset)
}

// OwnerSchoolID は応募データを所有するユーザーの学校ID(未所属ならnil)を返す(#1157)。
func (s *ApplicationService) OwnerSchoolID(applicationID uint) (*uint, error) {
	return s.appRepo.FindOwnerSchoolID(applicationID)
}

// ListForOwner は企業オーナー向け応募一覧。company_id 必須、所有権がなければ 403。
// プラットフォーム管理者は /api/admin/applications を使う（HRスコープと混ぜない）。
func (s *ApplicationService) ListForOwner(userID, companyID uint, status string, limit, offset int) ([]*models.UserApplicationStatus, int64, error) {
	if err := s.requireCompanyOwner(userID, companyID); err != nil {
		return nil, 0, err
	}
	return s.appRepo.FindAll(0, companyID, status, nil, limit, offset)
}

// UpdateStatusAsOwner は企業オーナーによる選考ステータス更新。
// 応募の company_id の所有者のみ許可し、遷移表は管理者相当を使う。
func (s *ApplicationService) UpdateStatusAsOwner(applicationID, userID uint, status string, notes *string) (*models.UserApplicationStatus, error) {
	app, err := s.findApplication(applicationID)
	if err != nil {
		return nil, err
	}
	if err := s.requireCompanyOwner(userID, app.CompanyID); err != nil {
		return nil, err
	}
	return s.UpdateStatus(applicationID, userID, status, notes, true)
}

// findApplication は応募を取得する。存在しないときだけ application_not_found（404 に写る）を付ける。
// DB 障害などはコードを付けずに返す（controller が 500 にする。SOCAIAGENT-776）。
// 以前は DB 障害も application_not_found にしていたので、DB が止まっていても 404 になっていた。
func (s *ApplicationService) findApplication(applicationID uint) (*models.UserApplicationStatus, error) {
	app, err := s.appRepo.FindByID(applicationID)
	if err == nil {
		return app, nil
	}
	if errors.Is(err, repository.ErrNotFound) {
		return nil, fmt.Errorf("application_not_found: 応募データが見つかりません: %w", err)
	}
	return nil, fmt.Errorf("応募データ取得エラー: %w", err)
}

// requireCompanyOwner は company_ownerships の所有者のみ通す。platform admin は通さない。
func (s *ApplicationService) requireCompanyOwner(userID, companyID uint) error {
	if companyID == 0 {
		return shared.ErrForbidden
	}
	owns, err := shared.UserOwnsCompany(s.access, userID, companyID)
	if err != nil {
		return err
	}
	if !owns {
		return shared.ErrForbidden
	}
	return nil
}

// GetCorrelation マッチングスコアと選考通過率の相関データを取得する。
// company_id 省略はプラットフォーム管理者のみ全社データを返す。一般ユーザーは 403。
// 指定時は管理者または当該企業の所有者のみ。
func (s *ApplicationService) GetCorrelation(userID, companyID uint) ([]map[string]any, error) {
	if err := s.authorizeCorrelation(userID, companyID); err != nil {
		return nil, err
	}
	if companyID > 0 {
		return s.appRepo.GetCorrelationByCompany(companyID)
	}
	return s.appRepo.GetGlobalCorrelation()
}

func (s *ApplicationService) authorizeCorrelation(userID, companyID uint) error {
	isAdmin, err := shared.UserIsAdmin(s.access, userID)
	if err != nil {
		return err
	}
	if companyID == 0 {
		if isAdmin {
			return nil
		}
		return shared.ErrForbidden
	}
	if isAdmin {
		return nil
	}
	owns, err := shared.UserOwnsCompany(s.access, userID, companyID)
	if err != nil {
		return err
	}
	if !owns {
		return shared.ErrForbidden
	}
	return nil
}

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

// InterviewLister は応募に付いた本選考の面接の予定（SOCAIAGENT-911。repositories.SelectionRepository が満たす）。
type InterviewLister interface {
	ListInterviews(ctx context.Context, applicationIDs []uint) ([]models.SelectionInterview, error)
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
	interviews InterviewLister
}

// SetInterviewLister は、公開日時を先にした不採用で面接の予定と重ならないかを見る読み口を設定する。
func (s *ApplicationService) SetInterviewLister(l InterviewLister) {
	s.interviews = l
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
	"not_applied":        {"applied"},
	"applied":            {"document_screening", "rejected", "withdrawn"},
	"document_screening": {"document_passed", "rejected", "withdrawn"},
	// 書類通過・面接予定からの不採用は、選考ステップの不合格と連動させるために足した（SOCAIAGENT-911）。
	"document_passed":       {"interview_scheduled", "rejected", "withdrawn"},
	"interview_scheduled":   {"interview_in_progress", "rejected", "withdrawn"},
	"interview_in_progress": {"offered", "rejected", "withdrawn"},
	"offered":               {"accepted", "withdrawn"},
}

const (
	// maxResultDiscloseDelay は不採用の公開日時を先に延ばせる上限。学生を長く待たせないため。
	maxResultDiscloseDelay = 14 * 24 * time.Hour
	// resultDisclosePastTolerance は公開日時に過去を指定したとき、時計のずれとして即時公開に寄せる幅。
	resultDisclosePastTolerance = 5 * time.Minute
)

// ErrInvalidResultDiscloseAt は不採用の公開日時の誤り（422）。
var ErrInvalidResultDiscloseAt = errors.New("invalid_result_disclose_at")

// resultDisclosure は不採用にするときの公開日時を検証し、同じ UPDATE で書く列を返す（SOCAIAGENT-911）。
// deferred が true なら公開日時まで学生へ見せず、通知もしない（前の状態を残す）。
// discloseAt が nil か今以前なら即時に公開する。
func resultDisclosure(app *models.UserApplicationStatus, discloseAt *time.Time, now time.Time) (map[string]any, bool, error) {
	if discloseAt == nil || !discloseAt.After(now) {
		if discloseAt != nil && discloseAt.Before(now.Add(-resultDisclosePastTolerance)) {
			return nil, false, fmt.Errorf("%w: 結果の公開日時に過去の日時は指定できません", ErrInvalidResultDiscloseAt)
		}
		return map[string]any{"result_disclose_at": now}, false, nil
	}
	if discloseAt.After(now.Add(maxResultDiscloseDelay)) {
		return nil, false, fmt.Errorf("%w: 結果の公開日時は14日以内にしてください", ErrInvalidResultDiscloseAt)
	}
	return map[string]any{
		"result_disclose_at":              discloseAt.UTC(),
		"status_before_result":            normalizeLegacyStatus(app.Status),
		"status_updated_at_before_result": app.StatusUpdatedAt,
	}, true, nil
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
		return nil, shared.ErrMatchCompanyMismatch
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
	return s.updateStatus(applicationID, userID, status, notes, isAdmin, role, nil)
}

// updateStatus の discloseAt は不採用の公開日時（企業だけが渡す）。不採用以外では使わない。
func (s *ApplicationService) updateStatus(applicationID uint, userID uint, status string, notes *string, isAdmin bool, actorRole string, discloseAt *time.Time) (*models.UserApplicationStatus, error) {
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
	now := time.Now()
	if !isAdmin && app.ResultHiddenFromStudent(now) {
		return s.updateHiddenRejectionByStudent(app, status, now)
	}

	current := normalizeLegacyStatus(app.Status)
	if terminalStatuses[current] {
		return nil, fmt.Errorf("application_already_closed: ステータス %s は終了状態のため更新できません", app.Status)
	}
	if !CanTransition(current, status, isAdmin) {
		return nil, fmt.Errorf("invalid_status_transition: %s から %s への遷移は許可されていません", app.Status, status)
	}

	var extra map[string]any
	deferred := false
	if status == "rejected" {
		extra, deferred, err = resultDisclosure(app, discloseAt, now)
		if err != nil {
			return nil, err
		}
		// メモは学生にも見える。公開日時前に書き換えると、それで結果が分かってしまう。
		if deferred && notes != nil && *notes != app.Notes {
			return nil, fmt.Errorf("%w: 公開日時を先にした不合格では、メモを同時に変更できません", ErrInvalidResultDiscloseAt)
		}
		if deferred {
			if err := s.ensureNoInterviewBefore(app.ID, now, *discloseAt); err != nil {
				return nil, err
			}
		}
	}

	// 読んだときの状態を条件に更新する。確認後に辞退などで状態が変わっていれば上書きしない。
	if err := s.appRepo.UpdateStatusWith(context.Background(), applicationID, app.Status, status, notes, extra); err != nil {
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
	if at, ok := extra["result_disclose_at"].(time.Time); ok {
		app.ResultDiscloseAt = &at
	}
	// 学校・企業が更新したときだけ学生へ知らせる（学生が自分で変えたときは知らせない）（#2033）
	// 公開日時を先にした不採用は、公開日時に NotifyDisclosedResults が知らせる。
	if isAdmin && !deferred && s.notifier != nil {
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

// ensureNoInterviewBefore は、今から公開日時までの間に面接の予定が無いかを見る（SOCAIAGENT-911）。
// 公開日時前の面接は学生に見えたまま残る（消すとそれで結果が分かる）ので、学生が参加して
// 誰も来ないことで結果が分かってしまう。その場合は公開日時を面接より前にしてもらう。
func (s *ApplicationService) ensureNoInterviewBefore(applicationID uint, now, discloseAt time.Time) error {
	if s.interviews == nil {
		return nil
	}
	ivs, err := s.interviews.ListInterviews(context.Background(), []uint{applicationID})
	if err != nil {
		return fmt.Errorf("面接の予定の取得エラー: %w", err)
	}
	for _, iv := range ivs {
		if !iv.ScheduledAt.Before(now) && iv.ScheduledAt.Before(discloseAt) {
			return fmt.Errorf("%w: 公開日時までの間に面接の予定があります。公開日時を面接より前にするか、すぐに公開してください", ErrInvalidResultDiscloseAt)
		}
	}
	return nil
}

// updateHiddenRejectionByStudent は、公開日時前の不採用に学生が操作したときの処理（SOCAIAGENT-911）。
// 学生には不合格前の状態が見えているので、その状態からの遷移として扱う（エラーの文言からも不採用を漏らさない）。
// 辞退は受け付け、不採用を辞退で置き換える。学生は結果を知る前に辞退したことになり、通知も出さない。
func (s *ApplicationService) updateHiddenRejectionByStudent(app *models.UserApplicationStatus, status string, now time.Time) (*models.UserApplicationStatus, error) {
	visible, _ := app.StatusForStudent(now)
	if !CanTransition(visible, status, false) {
		return nil, fmt.Errorf("invalid_status_transition: %s から %s への遷移は許可されていません", visible, status)
	}
	if err := s.appRepo.ReplaceHiddenRejection(context.Background(), app.ID, status, now); err != nil {
		if errors.Is(err, repositories.ErrStatusConflict) {
			return nil, fmt.Errorf("application_status_conflict: 他の人が先にステータスを更新しました。画面を再読み込みしてください")
		}
		return nil, fmt.Errorf("ステータス更新エラー: %w", err)
	}
	s.recordStatusEvent(app.ID, app.UserID, app.Status, status, "student")
	app.Status = status
	app.StatusBeforeResult, app.StatusUpdatedAtBeforeResult = nil, nil
	return app, nil
}

// NotifyDisclosedResults は公開日時を過ぎた不採用を学生へ知らせる（SOCAIAGENT-911。定期実行）。
// 1回で扱う件数を絞り、残りは次の回に回す。
func (s *ApplicationService) NotifyDisclosedResults(now time.Time) {
	// 通知先が無いまま取ると、通知済みとして消費してしまう
	if s.notifier == nil {
		return
	}
	apps, err := s.appRepo.ClaimDisclosedRejections(context.Background(), now, 200)
	if err != nil {
		log.Printf("[Application] disclosed results claim failed: %v\n", err)
	}
	for _, app := range apps {
		if n, ok := notification.ApplicationStatusNotice(app.UserID, app.ID, "rejected", app.Company.Name); ok {
			s.notifier.Notify(n)
		}
	}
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
		shown := app.Status
		if !isAdmin {
			// 公開日時前の不採用を文言で漏らさない（SOCAIAGENT-911）
			shown, _ = app.StatusForStudent(time.Now())
		}
		return nil, fmt.Errorf("application_not_offered: 内定状態でないため承諾できません（現在: %s）", shown)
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
// studentName は学生の氏名の部分一致で絞る（空なら絞らない）。
func (s *ApplicationService) ListForAdmin(userID, companyID uint, status string, schoolID *uint, studentName string, limit, offset int) ([]*models.UserApplicationStatus, int64, error) {
	return s.appRepo.FindAll(userID, companyID, status, schoolID, studentName, limit, offset)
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
	return s.appRepo.FindAll(0, companyID, status, nil, "", limit, offset)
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

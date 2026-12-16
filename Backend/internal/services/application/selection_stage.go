package application

// 本選考の選考ステップと面接の予定（SOCAIAGENT-911）。
//
// 選考ステップ（書類・一次・二次・最終・内定・不合格）は、既存の選考ステータス
// （user_application_statuses.status）とは別の軸として application_stages に持つ。
// 進めるときはステータスを書き換えない。不合格にしたときだけステータスも不採用にし、
// 結果の公開日時までは学生に不合格前の状態を見せる（ApplicationService.updateStatus）。
// ステータスが終わった応募（内定承諾・辞退・不採用・未応募）のステップは動かさない。

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/services/shared"
)

const (
	StageScreening = "screening"
	StageOffer     = "offer"
	// StageRejected は状態としての不合格。明細では最後の行の result=rejected で表す。
	StageRejected = "rejected"

	stageResultPending  = "pending"
	stageResultPassed   = "passed"
	stageResultRejected = "rejected"

	maxMeetingURLLength = 512
)

// selectionStageOrder は進む順。逆行・段飛ばしはしない（FR-1 の順のとおり）。
var selectionStageOrder = []string{StageScreening, "first", "second", "final", StageOffer}

// meetingPathPatterns は面接リンクとして受け付けるパス。正規ホスト上の転送ページ
// （例: Meet の linkredirect）を経由して外部へ誘導されないよう、会議に入るパスだけを許す。
// frontend/lib/selection-interview.ts と揃えること。
var meetingPathPatterns = map[string]*regexp.Regexp{
	"zoom": regexp.MustCompile(`^/(j|w|my)/[A-Za-z0-9._-]+$`),
	"meet": regexp.MustCompile(`^/[a-z]{3}-[a-z]{4}-[a-z]{3}$`),
}

// asciiHost はホスト名が英小文字・数字・ハイフン・ドットだけか（全角記号などで見た目を偽らせない）。
var asciiHost = regexp.MustCompile(`^[a-z0-9.-]+$`)

// interviewStages は面接を設定できる段階。
var interviewStages = []string{"first", "second", "final"}

var (
	// ErrSelectionInvalid は入力値の誤り（422）。
	ErrSelectionInvalid = errors.New("selection_invalid")
	// ErrSelectionConflict は不正な遷移・終わった選考・同時更新（409）。
	ErrSelectionConflict = errors.New("selection_conflict")
)

// SelectionStore は選考ステップと面接の永続化。
type SelectionStore interface {
	ListStages(ctx context.Context, applicationIDs []uint) ([]models.ApplicationStage, error)
	SaveStageMove(ctx context.Context, applicationID, closeID uint, closeResult string, inserts []models.ApplicationStage, now time.Time) error
	CreateInterview(ctx context.Context, iv *models.SelectionInterview, studentUserID uint) error
	ListInterviews(ctx context.Context, applicationIDs []uint) ([]models.SelectionInterview, error)
}

type selectionApplicationFinder interface {
	FindByID(id uint) (*models.UserApplicationStatus, error)
}

// selectionRejecter は不合格にしたときに選考ステータスも不採用にする（ApplicationService が満たす）。
type selectionRejecter interface {
	UpdateStatusForCompanyPortal(applicationID, companyID uint, status string, notes *string, discloseAt *time.Time) (*models.UserApplicationStatus, error)
}

// SelectionService は選考ステップの遷移ルールと面接の予定をまとめる。
type SelectionService struct {
	apps   selectionApplicationFinder
	store  SelectionStore
	reject selectionRejecter
	now    func() time.Time
}

func NewSelectionService(apps selectionApplicationFinder, store SelectionStore, reject selectionRejecter) *SelectionService {
	return &SelectionService{apps: apps, store: store, reject: reject, now: time.Now}
}

// InterviewInput は面接の設定内容。
type InterviewInput struct {
	Stage           string
	ScheduledAt     time.Time
	MeetingProvider string
	MeetingURL      string
}

// CanMoveStage は current から next へ進めるかを返す。
// 次の段階へ1つ進むか、内定より前の段階から不合格にするかだけを許す。
func CanMoveStage(current, next string) bool {
	if current == StageOffer || current == StageRejected {
		return false
	}
	i := slices.Index(selectionStageOrder, current)
	if i < 0 {
		return false
	}
	if next == StageRejected {
		return true
	}
	return slices.Index(selectionStageOrder, next) == i+1
}

// currentStage は明細（id 昇順）から今の段階と、その行を返す。
// 行が無い応募は書類として扱う（既存の応募はバックフィルしない）。
func currentStage(rows []models.ApplicationStage) (string, *models.ApplicationStage) {
	if len(rows) == 0 {
		return StageScreening, nil
	}
	last := &rows[len(rows)-1]
	if last.Result == stageResultRejected {
		return StageRejected, last
	}
	return last.Stage, last
}

// planStageMove は遷移を明細の変更へ写す。今の行を閉じ、次の段階の行を足す。
// 行が無い応募は、書類の行を結果付きで足してから進める（履歴に書類の結果を残すため）。
func planStageMove(applicationID uint, row *models.ApplicationStage, next string, now time.Time) (uint, string, []models.ApplicationStage) {
	closeResult := stageResultPassed
	if next == StageRejected {
		closeResult = stageResultRejected
	}
	var closeID uint
	var inserts []models.ApplicationStage
	if row == nil {
		decided := now
		inserts = append(inserts, models.ApplicationStage{
			ApplicationID: applicationID, Stage: StageScreening, Result: closeResult, DecidedAt: &decided,
		})
	} else {
		closeID = row.ID
	}
	if next != StageRejected {
		inserts = append(inserts, models.ApplicationStage{
			ApplicationID: applicationID, Stage: next, Result: stageResultPending,
		})
	}
	return closeID, closeResult, inserts
}

// companyApplication は企業スコープの応募を返す。他社と存在しないIDは区別せず 403。
func (s *SelectionService) companyApplication(companyID, applicationID uint) (*models.UserApplicationStatus, error) {
	if companyID == 0 {
		return nil, shared.ErrForbidden
	}
	app, err := s.apps.FindByID(applicationID)
	if err != nil || app == nil || app.CompanyID != companyID {
		return nil, shared.ErrForbidden
	}
	return app, nil
}

// isOpenApplication は選考ステータスが進行中か。終了状態と未応募は false。
func isOpenApplication(app *models.UserApplicationStatus) bool {
	return isOpenStatus(app.Status)
}

func isOpenStatus(status string) bool {
	status = normalizeLegacyStatus(status)
	return status != "not_applied" && !terminalStatuses[status]
}

func (s *SelectionService) stageOf(ctx context.Context, applicationID uint) (string, *models.ApplicationStage, error) {
	rows, err := s.store.ListStages(ctx, []uint{applicationID})
	if err != nil {
		return "", nil, fmt.Errorf("選考ステップ取得エラー: %w", err)
	}
	stage, row := currentStage(rows)
	return stage, row, nil
}

// MoveStage は企業ポータルから選考ステップを1つ進める、または不合格にする。
// discloseAt は不合格の結果を学生に見せ始める日時（nil は即時）。不合格以外では使わない。
func (s *SelectionService) MoveStage(ctx context.Context, companyID, applicationID uint, next string, discloseAt *time.Time) (*models.UserApplicationStatus, string, error) {
	app, err := s.companyApplication(companyID, applicationID)
	if err != nil {
		return nil, "", err
	}
	if next != StageRejected && !slices.Contains(selectionStageOrder, next) {
		return nil, "", fmt.Errorf("%w: 選考ステップの値が正しくありません", ErrSelectionInvalid)
	}
	if !isOpenApplication(app) {
		return nil, "", fmt.Errorf("%w: 選考が終わった応募のステップは変更できません", ErrSelectionConflict)
	}
	current, row, err := s.stageOf(ctx, app.ID)
	if err != nil {
		return nil, "", err
	}
	if !CanMoveStage(current, next) {
		return nil, "", fmt.Errorf("%w: 今の選考ステップからは、その段階へ変更できません", ErrSelectionConflict)
	}
	if next == StageRejected {
		return s.rejectStage(ctx, companyID, app, row, discloseAt)
	}
	// ponytail: ステータスの確認と保存は同じトランザクションではない。確認直後に学生が辞退すると、
	// 辞退した応募のステップが1つ進みうる（ステップの二重更新は Repository の条件付き UPDATE と UNIQUE で防ぐ）。
	// 影響はボードの表示だけなので許容する。厳密にするなら応募行を FOR UPDATE で読む。
	now := s.now()
	closeID, closeResult, inserts := planStageMove(app.ID, row, next, now)
	if err := s.store.SaveStageMove(ctx, app.ID, closeID, closeResult, inserts, now); err != nil {
		if errors.Is(err, repositories.ErrStageConflict) {
			return nil, "", fmt.Errorf("%w: 他の人が先に選考ステップを更新しました。画面を再読み込みしてください", ErrSelectionConflict)
		}
		return nil, "", fmt.Errorf("選考ステップ更新エラー: %w", err)
	}
	return app, next, nil
}

// rejectStage は選考ステータスを不採用にしてから、ステップの明細に不合格を残す。
// ステータスが正（学生への見え方・通知・遷移表はステータス側で決まる）なので先に書く。
// 明細の保存に失敗しても、一覧はステータスから不合格を出す（ForCompanyApplications）ので成功として返す。
func (s *SelectionService) rejectStage(ctx context.Context, companyID uint, app *models.UserApplicationStatus, row *models.ApplicationStage, discloseAt *time.Time) (*models.UserApplicationStatus, string, error) {
	if s.reject == nil {
		return nil, "", errors.New("選考ステータスの更新が設定されていません")
	}
	updated, err := s.reject.UpdateStatusForCompanyPortal(app.ID, companyID, "rejected", nil, discloseAt)
	if err != nil {
		msg := err.Error()
		switch {
		case errors.Is(err, shared.ErrForbidden):
			return nil, "", err
		case errors.Is(err, ErrInvalidResultDiscloseAt):
			return nil, "", fmt.Errorf("%w: %s", ErrSelectionInvalid, strings.TrimPrefix(msg, ErrInvalidResultDiscloseAt.Error()+": "))
		case strings.HasPrefix(msg, "invalid_status_transition:"), strings.HasPrefix(msg, "application_already_closed:"):
			return nil, "", fmt.Errorf("%w: 今の選考ステータスからは不合格にできません", ErrSelectionConflict)
		case strings.HasPrefix(msg, "application_status_conflict:"):
			return nil, "", fmt.Errorf("%w: 他の人が先に選考ステータスを更新しました。画面を再読み込みしてください", ErrSelectionConflict)
		}
		return nil, "", fmt.Errorf("選考ステータス更新エラー: %w", err)
	}
	now := s.now()
	closeID, closeResult, inserts := planStageMove(app.ID, row, StageRejected, now)
	if err := s.store.SaveStageMove(ctx, app.ID, closeID, closeResult, inserts, now); err != nil {
		log.Printf("[Selection] stage history save failed after rejection application=%d: %v\n", app.ID, err)
	}
	return updated, StageRejected, nil
}

// validMeetingURL は面接リンクがプロバイダの正規ホストの https URL かを返す。
// 学生に任意の URL を踏ませないため、ホストは完全一致（Zoom はサブドメインも可）で見る。
func validMeetingURL(provider, raw string) bool {
	if raw == "" || len(raw) > maxMeetingURLLength {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Opaque != "" {
		return false
	}
	pathOK, ok := meetingPathPatterns[provider]
	if !ok || !pathOK.MatchString(u.Path) {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if !asciiHost.MatchString(host) {
		return false
	}
	if provider == "zoom" {
		return host == "zoom.us" || strings.HasSuffix(host, ".zoom.us")
	}
	return host == "meet.google.com"
}

// CreateInterview は応募に面接の予定と面接リンクを設定する。
func (s *SelectionService) CreateInterview(ctx context.Context, companyID, applicationID uint, in InterviewInput) (*models.SelectionInterview, error) {
	app, err := s.companyApplication(companyID, applicationID)
	if err != nil {
		return nil, err
	}
	switch {
	case !slices.Contains(interviewStages, in.Stage):
		return nil, fmt.Errorf("%w: 面接の段階は一次・二次・最終から選んでください", ErrSelectionInvalid)
	case in.ScheduledAt.IsZero():
		return nil, fmt.Errorf("%w: 面接の日時を入力してください", ErrSelectionInvalid)
	case in.MeetingProvider != "zoom" && in.MeetingProvider != "meet":
		return nil, fmt.Errorf("%w: 面接ツールは Zoom か Google Meet を選んでください", ErrSelectionInvalid)
	case !validMeetingURL(in.MeetingProvider, in.MeetingURL):
		return nil, fmt.Errorf("%w: 面接リンクは選んだツールの https の URL を入力してください", ErrSelectionInvalid)
	}
	if !isOpenApplication(app) {
		return nil, fmt.Errorf("%w: 選考が終わった応募には面接を設定できません", ErrSelectionConflict)
	}
	current, _, err := s.stageOf(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	if current == StageRejected || current == StageOffer {
		return nil, fmt.Errorf("%w: 選考が終わった応募には面接を設定できません", ErrSelectionConflict)
	}
	// ponytail: 判定と保存の間に不合格になると、不合格の応募に面接が付きうる。
	// 学生側は、不合格にした後に作られた面接を返さない（InterviewsForStudent）ので、参加リンクは表に出ない。
	iv := &models.SelectionInterview{
		ApplicationID:   app.ID,
		Stage:           in.Stage,
		ScheduledAt:     in.ScheduledAt,
		MeetingProvider: in.MeetingProvider,
		MeetingURL:      in.MeetingURL,
	}
	if err := s.store.CreateInterview(ctx, iv, app.UserID); err != nil {
		return nil, fmt.Errorf("面接の保存エラー: %w", err)
	}
	return iv, nil
}

// ForCompanyApplications は企業ポータルの一覧に添える、今の段階と面接の予定を返す。
// apps は企業スコープで取得済みのもの。他社の応募が混ざっていても返さない（fail-close）。
func (s *SelectionService) ForCompanyApplications(ctx context.Context, companyID uint, apps []*models.UserApplicationStatus) (map[uint]string, map[uint][]models.SelectionInterview, error) {
	if companyID == 0 {
		return nil, nil, shared.ErrForbidden
	}
	ids := make([]uint, 0, len(apps))
	for _, a := range apps {
		if a.CompanyID == companyID {
			ids = append(ids, a.ID)
		}
	}
	stages := make(map[uint]string, len(ids))
	interviews := map[uint][]models.SelectionInterview{}
	if len(ids) == 0 {
		return stages, interviews, nil
	}
	rows, err := s.store.ListStages(ctx, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("選考ステップ取得エラー: %w", err)
	}
	byApp := map[uint][]models.ApplicationStage{}
	for _, r := range rows {
		byApp[r.ApplicationID] = append(byApp[r.ApplicationID], r)
	}
	rejected := map[uint]bool{}
	for _, a := range apps {
		if normalizeLegacyStatus(a.Status) == "rejected" {
			rejected[a.ID] = true
		}
	}
	for _, id := range ids {
		stages[id], _ = currentStage(byApp[id])
		// 選考ステータスで不採用にした応募も不合格の列に出す（ステータスとステップを連動させる）。
		if rejected[id] {
			stages[id] = StageRejected
		}
	}
	ivs, err := s.store.ListInterviews(ctx, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("面接取得エラー: %w", err)
	}
	for _, iv := range ivs {
		if slices.Contains(ids, iv.ApplicationID) {
			interviews[iv.ApplicationID] = append(interviews[iv.ApplicationID], iv)
		}
	}
	return stages, interviews, nil
}

// InterviewsForStudent は学生本人の応募に付いた面接の予定を返す。
// 学生に見える選考ステータスが終わった応募の面接は返さない。参加リンクを踏ませないため。
// 公開日時前の不採用は進行中に見えているので返す。消すと面接が消えたことで結果が分かってしまう。
// 不合格はステータスと連動するので、ステップの明細は見ない。
func (s *SelectionService) InterviewsForStudent(ctx context.Context, userID uint, apps []*models.UserApplicationStatus) (map[uint][]models.SelectionInterview, error) {
	out := map[uint][]models.SelectionInterview{}
	now := s.now()
	ids := make([]uint, 0, len(apps))
	for _, a := range apps {
		visible, _ := a.StatusForStudent(now)
		if a.UserID == userID && isOpenStatus(visible) {
			ids = append(ids, a.ID)
		}
	}
	if userID == 0 || len(ids) == 0 {
		return out, nil
	}
	ivs, err := s.store.ListInterviews(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("面接取得エラー: %w", err)
	}
	// 公開日時前の不採用は、不合格にした時刻（status_updated_at）より後に作られた面接を返さない。
	// 不合格と面接の設定が競合したときに付いた面接で、学生には元から無かったものなので、消しても何も変わって見えない。
	rejectedAt := map[uint]time.Time{}
	for _, a := range apps {
		if a.ResultHiddenFromStudent(now) && a.StatusUpdatedAt != nil {
			rejectedAt[a.ID] = *a.StatusUpdatedAt
		}
	}
	for _, iv := range ivs {
		if !slices.Contains(ids, iv.ApplicationID) {
			continue
		}
		if at, ok := rejectedAt[iv.ApplicationID]; ok && iv.CreatedAt.After(at) {
			continue
		}
		out[iv.ApplicationID] = append(out[iv.ApplicationID], iv)
	}
	return out, nil
}

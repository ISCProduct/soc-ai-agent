package company

// 企業ポータルのダッシュボードと応募者管理（#1320）。
//
// company_id は必ず JWT 由来の値を使い、クエリパラメータやボディから
// 受け取った企業指定は無視する（#1094 / #1319 の共通方針）。
// 他社リソースを指定された場合は 404 ではなく 403 を返す。
// 404 にすると「そのIDが存在するか」が漏れる（#1156）。

import (
	"Backend/internal/models"
	"errors"
	"net/http"
	"strings"
	"time"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/services/application"
	"Backend/internal/services/shared"

	"github.com/labstack/echo/v4"
)

// newCandidateWindowDays は「新着候補者」とみなす日数。
// ダッシュボードで今週の動きが分かる粒度にする。
const newCandidateWindowDays = 7

type portalApplicationLister interface {
	ListForCompanyPortal(companyID uint, status string, limit, offset int) ([]*models.UserApplicationStatus, int64, error)
	CountPendingForCompanyPortal(companyID uint) (int64, error)
	CountStatusesForCompanyPortal(companyID uint) (map[string]int64, error)
	UpdateStatusForCompanyPortal(applicationID, companyID uint, status string, notes *string, discloseAt *time.Time) (*models.UserApplicationStatus, error)
}

type portalJobCounter interface {
	CountPublishedJobPositions(companyID uint) (int64, error)
}

type portalStudentCounter interface {
	CountNewStudents(companyID uint, since time.Time) (int64, error)
	// VisibleStudentNames はスカウト公開に同意した学生の氏名のみを返す。
	// 同意していない応募者は含まれない。
	VisibleStudentNames(companyID uint, userIDs []uint) (map[uint]string, error)
}

type CompanyPortalApplicationController struct {
	apps      portalApplicationLister
	jobs      portalJobCounter
	students  portalStudentCounter
	selection portalSelection
}

func NewCompanyPortalApplicationController(
	apps portalApplicationLister,
	jobs portalJobCounter,
	students portalStudentCounter,
) *CompanyPortalApplicationController {
	return &CompanyPortalApplicationController{apps: apps, jobs: jobs, students: students}
}

// DashboardResponse はポータルトップの集計。
//
// 応募も求人も0件の状態が通常なので、その場合もエラーにせず0を返す。
// 「何もない」ことが分かれば、UI 側が次の導線を出せる。
type DashboardResponse struct {
	PendingApplications int64 `json:"pending_applications"`
	PublishedJobs       int64 `json:"published_jobs"`
	NewCandidates       int64 `json:"new_candidates"`
	// NewCandidateWindowDays は new_candidates が何日ぶんかを示す。
	// UI 側で「過去7日」と出すために返す。
	NewCandidateWindowDays int `json:"new_candidate_window_days"`
	// StatusCounts は選考ステータスごとの件数。0件の段階は含まれない。
	StatusCounts map[string]int64 `json:"status_counts"`
}

// Dashboard GET /api/company-portal/dashboard
//
// 集計を1リクエストにまとめる。画面表示のたびに3本叩かせると、
// 遅いうえに件数の基準時刻がずれる。
func (c *CompanyPortalApplicationController) Dashboard(ctx echo.Context) error {
	companyID, ok := echoCompanyID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}

	pending, err := c.apps.CountPendingForCompanyPortal(companyID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	jobs, err := c.jobs.CountPublishedJobPositions(companyID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	since := time.Now().AddDate(0, 0, -newCandidateWindowDays)
	candidates, err := c.students.CountNewStudents(companyID, since)
	if err != nil {
		return httpapi.InternalError(err)
	}
	counts, err := c.apps.CountStatusesForCompanyPortal(companyID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	if counts == nil {
		counts = map[string]int64{}
	}

	return ctx.JSON(http.StatusOK, DashboardResponse{
		PendingApplications:    pending,
		PublishedJobs:          jobs,
		NewCandidates:          candidates,
		NewCandidateWindowDays: newCandidateWindowDays,
		StatusCounts:           counts,
	})
}

// applicationItem は応募1件分。
//
// entity をそのまま返すとJSONタグが無くGoのフィールド名で出るため、
// 他のAPIと同じ snake_case になるよう明示的に組み立てる
// （管理者向けの controllers.jsonAdminApplicationList と同じ方針）。
//
// StudentName はスカウト公開に同意した学生のみ入る。同意が無ければ空文字。
// 「自社に応募した学生を同意の有無に関わらず見せるか」は #1319 で未決定のため、
// 決まるまでは既存の同意ルール(visibleStudents)をそのまま適用する。
type applicationItem struct {
	ID              uint       `json:"id"`
	UserID          uint       `json:"user_id"`
	StudentName     string     `json:"student_name"`
	Status          string     `json:"status"`
	Notes           string     `json:"notes"`
	AppliedAt       *time.Time `json:"applied_at"`
	StatusUpdatedAt *time.Time `json:"status_updated_at"`
	CreatedAt       time.Time  `json:"created_at"`
	// SelectionStage は本選考の選考ステップ（SOCAIAGENT-911）。ステップ未設定の応募は screening。
	SelectionStage string `json:"selection_stage,omitempty"`
	// Interviews はこの応募に設定した面接の予定（日時順）。
	Interviews []models.SelectionInterview `json:"interviews,omitempty"`
	// ResultDiscloseAt は不採用を学生に見せ始める日時。それまで学生には不合格前の状態が見える。
	ResultDiscloseAt *time.Time `json:"result_disclose_at,omitempty"`
}

func toApplicationItem(a *models.UserApplicationStatus, studentName string) applicationItem {
	item := applicationItem{
		ID:              a.ID,
		UserID:          a.UserID,
		StudentName:     studentName,
		Status:          a.Status,
		Notes:           a.Notes,
		AppliedAt:       a.AppliedAt,
		StatusUpdatedAt: a.StatusUpdatedAt,
		CreatedAt:       a.CreatedAt,
	}
	// 不採用以外では意味が無いので出さない。
	if a.Status == "rejected" {
		item.ResultDiscloseAt = a.ResultDiscloseAt
	}
	return item
}

type applicationListResponse struct {
	Applications []applicationItem `json:"applications"`
	Total        int64             `json:"total"`
	Limit        int               `json:"limit"`
	Offset       int               `json:"offset"`
}

// List GET /api/company-portal/applications
//
// 絞り込みは status のみ。求人での絞り込み(job_id)は
// user_application_statuses に求人の紐付けが無いため提供しない(#1321 の範囲)。
func (c *CompanyPortalApplicationController) List(ctx echo.Context) error {
	companyID, ok := echoCompanyID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}

	// limit は 100 で頭打ち（未指定・0・数値以外は既定値）。100 を超えたら既定値に戻していたのを他の一覧と揃えた（SOCAIAGENT-973）
	limit := httpapi.LimitQuery(ctx, "limit", 30)
	offset := max(httpapi.IntQuery(ctx, "offset", 0), 0)

	status := strings.TrimSpace(ctx.QueryParam("status"))
	apps, total, err := c.apps.ListForCompanyPortal(companyID, status, limit, offset)
	if err != nil {
		return mapPortalApplicationError(err)
	}

	// 氏名は同意済みの学生だけ付ける。取れなかった応募者は空文字のままにし、
	// UI 側で「非公開」と出す。ここで users を直接引くと同意チェックを
	// 迂回する経路が増えるため、必ず visibleStudents 経由で解決する。
	userIDs := make([]uint, 0, len(apps))
	for _, a := range apps {
		userIDs = append(userIDs, a.UserID)
	}
	names, err := c.students.VisibleStudentNames(companyID, userIDs)
	if err != nil {
		return httpapi.InternalError(err)
	}

	var stages map[uint]string
	var interviews map[uint][]models.SelectionInterview
	if c.selection != nil {
		stages, interviews, err = c.selection.ForCompanyApplications(ctx.Request().Context(), companyID, apps)
		if err != nil {
			// 選考ステップは後から足した情報なので、取れなくても応募一覧は返す。
			// selection_stage が無いことで、画面はボードの代わりにエラーを出す。
			httpapi.LogError(err)
			stages, interviews = nil, nil
		}
	}

	items := make([]applicationItem, len(apps))
	for i, a := range apps {
		items[i] = toApplicationItem(a, names[a.UserID])
		items[i].SelectionStage = stages[a.ID]
		items[i].Interviews = interviews[a.ID]
	}

	return ctx.JSON(http.StatusOK, applicationListResponse{
		Applications: items,
		Total:        total,
		Limit:        limit,
		Offset:       offset,
	})
}

type updateApplicationStatusBody struct {
	Status string  `json:"status"`
	Notes  *string `json:"notes"`
	// ResultDiscloseAt は不採用の公開日時（SOCAIAGENT-911）。省略すると即時に公開する。
	ResultDiscloseAt *time.Time `json:"result_disclose_at"`
}

// UpdateStatus PATCH /api/company-portal/applications/:id/status
//
// 選考ステータスの変更は破壊的操作なので owner のみ許す（#1319 の共通方針）。
func (c *CompanyPortalApplicationController) UpdateStatus(ctx echo.Context) error {
	companyID, ok := echoCompanyID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	if !middleware.CompanyUserIsOwner(ctx.Request().Context()) {
		return httpapi.NewAPIError(http.StatusForbidden, httpapi.ErrCodeForbidden, "選考ステータスの更新は管理者のみ行えます")
	}

	id, apiErr := httpapi.UintParam(ctx, "id")
	if apiErr != nil {
		return apiErr
	}

	var body updateApplicationStatusBody
	if err := ctx.Bind(&body); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}
	if strings.TrimSpace(body.Status) == "" {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "status は必須です")
	}

	app, err := c.apps.UpdateStatusForCompanyPortal(id, companyID, body.Status, body.Notes, body.ResultDiscloseAt)
	if err != nil {
		return mapPortalApplicationError(err)
	}
	// 一覧と同じ形で返す。氏名は一覧で解決済みのものを使うため、ここでは空。
	return ctx.JSON(http.StatusOK, toApplicationItem(app, ""))
}

// mapPortalApplicationError はサービス層のエラーをHTTPへ写す。
//
// 他社リソースと存在しないIDはどちらも 403 にまとめる。
// 区別すると、存在するIDかどうかを総当たりで調べられる。
func mapPortalApplicationError(err error) error {
	if errors.Is(err, shared.ErrForbidden) {
		return httpapi.NewAPIError(http.StatusForbidden, httpapi.ErrCodeForbidden, "この応募を操作する権限がありません")
	}
	if errors.Is(err, application.ErrInvalidResultDiscloseAt) {
		return httpapi.NewAPIError(http.StatusUnprocessableEntity, httpapi.ErrCodeValidationError,
			strings.TrimPrefix(err.Error(), application.ErrInvalidResultDiscloseAt.Error()+": "))
	}

	msg := err.Error()
	switch {
	case strings.HasPrefix(msg, "invalid_status_transition:"):
		return httpapi.NewAPIError(http.StatusConflict, httpapi.ErrCodeInvalidStatus, msg)
	case strings.HasPrefix(msg, "application_already_closed:"):
		return httpapi.NewAPIError(http.StatusConflict, httpapi.ErrCodeInvalidStatus, msg)
	case strings.HasPrefix(msg, "application_status_conflict:"):
		return httpapi.NewAPIError(http.StatusConflict, httpapi.ErrCodeInvalidStatus, msg)
	case strings.HasPrefix(msg, "invalid_status:"):
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, msg)
	case strings.HasPrefix(msg, "application_not_found:"):
		// 企業スコープ外と区別しない。
		return httpapi.NewAPIError(http.StatusForbidden, httpapi.ErrCodeForbidden, "この応募を操作する権限がありません")
	}
	return httpapi.InternalError(err)
}

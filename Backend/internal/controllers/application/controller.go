package application

import (
	"Backend/domain/repository"
	"Backend/internal/controllers/httpapi"
	"Backend/internal/models"
	"Backend/internal/services/interfaces"
	"Backend/internal/services/school"
	"Backend/internal/services/shared"
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

// ApplicationController 応募・選考ステータス管理コントローラー
type ApplicationController struct {
	appService interfaces.ApplicationService
	schools    *school.SchoolService
	interviews studentInterviewLister
}

// studentInterviewLister は学生本人の応募に付いた本選考の面接の予定（SOCAIAGENT-911）。
type studentInterviewLister interface {
	InterviewsForStudent(ctx context.Context, userID uint, apps []*models.UserApplicationStatus) (map[uint][]models.SelectionInterview, error)
}

// SetSelectionInterviews は応募一覧に面接の予定を添えるサービスを注入する。未設定なら添えない。
func (c *ApplicationController) SetSelectionInterviews(l studentInterviewLister) {
	c.interviews = l
}

func NewApplicationController(appService interfaces.ApplicationService) *ApplicationController {
	return &ApplicationController{appService: appService}
}

// SetSchoolAccess は管理者の担当校スコープ検証に使うサービスを注入する(#1157)。
// 未設定のまま管理者向けエンドポイントを呼ぶと fail-closed で拒否する。
func (c *ApplicationController) SetSchoolAccess(schools *school.SchoolService) {
	c.schools = schools
}

// applicationErrorStatus はサービス層エラーメッセージの先頭コード（application_service.go参照。
// docs/requirements/application-status-transition.md §11 準拠）と対応するHTTPステータス。
var applicationErrorStatus = map[string]int{
	"application_not_found":        http.StatusNotFound,
	"forbidden":                    http.StatusForbidden,
	"application_already_closed":   http.StatusConflict,
	"invalid_status_transition":    http.StatusConflict,
	"application_not_offered":      http.StatusConflict,
	"duplicate_active_application": http.StatusConflict,
	"application_status_conflict":  http.StatusConflict,
}

// mapApplicationError はサービス層エラー（"コード: 詳細" 形式）を、JSONの code フィールドが
// 一致する echo.HTTPError に変換する。無効なステータス（invalid_status）は入力エラーとして 400、
// それ以外のコードの無いエラーは想定外（DB 障害など）として 500 にする（SOCAIAGENT-776）。
func mapApplicationError(err error) error {
	msg := err.Error()
	for code, status := range applicationErrorStatus {
		if strings.HasPrefix(msg, code+":") {
			return httpapi.NewAPIError(status, code, msg)
		}
	}
	// 無効なステータスの送信は入力エラー（今までどおり 400。本文の形も変えない）
	if strings.HasPrefix(msg, "invalid_status:") {
		return echo.NewHTTPError(http.StatusBadRequest, msg)
	}
	// 以前は未知のエラーも 400 にして、本文に DB の文言を出していた。本文に出さずログに残して 500 にする
	return httpapi.InternalError(err)
}

// Apply POST /api/applications - 企業への応募登録
func (c *ApplicationController) Apply(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "認証が必要です")
	}

	var req struct {
		UserID    uint `json:"user_id"` // 互換のため受け取るが無視する
		CompanyID uint `json:"company_id"`
		MatchID   uint `json:"match_id"`
	}
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid request body")
	}
	if req.CompanyID == 0 || req.MatchID == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "company_id, match_id は必須です")
	}

	app, err := c.appService.Apply(userID, req.CompanyID, req.MatchID)
	if err != nil {
		switch {
		case errors.Is(err, shared.ErrNotFound):
			return echo.NewHTTPError(http.StatusNotFound, "match not found")
		case errors.Is(err, shared.ErrForbidden):
			return echo.NewHTTPError(http.StatusForbidden, "他人のmatchには応募できません")
		case errors.Is(err, shared.ErrDuplicateActiveApplication):
			return echo.NewHTTPError(http.StatusConflict, "duplicate_active_application")
		case errors.Is(err, shared.ErrMatchCompanyMismatch):
			return echo.NewHTTPError(http.StatusBadRequest, shared.ErrMatchCompanyMismatch.Error())
		default:
			// 以前は DB 障害も 400 にして、本文に DB の文言を出していた（SOCAIAGENT-967）
			return httpapi.InternalError(err)
		}
	}

	return ctx.JSON(http.StatusCreated, map[string]any{
		"id":         app.ID,
		"user_id":    app.UserID,
		"company_id": app.CompanyID,
		"match_id":   app.MatchID,
		"status":     app.Status,
		"applied_at": app.AppliedAt,
	})
}

// UpdateStatus PUT /api/applications/{id} - 選考ステータス更新
func (c *ApplicationController) UpdateStatus(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "認証が必要です")
	}

	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 64)
	if err != nil || id == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid application ID")
	}

	var req struct {
		UserID  uint    `json:"user_id"` // 互換のため受け取るが無視する
		Status  string  `json:"status"`
		Notes   *string `json:"notes"`
		IsAdmin bool    `json:"is_admin"` // クライアント指定は無視（権限昇格防止）
	}
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid request body")
	}
	if req.Status == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "status は必須です")
	}

	app, err := c.appService.UpdateStatus(uint(id), userID, req.Status, nil, false)
	if err != nil {
		return mapApplicationError(err)
	}

	return ctx.JSON(http.StatusOK, map[string]any{
		"id":     app.ID,
		"status": app.Status,
		"notes":  app.Notes,
	})
}

// AdminUpdateStatus PATCH /api/admin/applications/{id}/status - 管理者による選考ステータス更新。
// isAdmin は常に true 固定（クライアント入力からは取らない。#1016）。
func (c *ApplicationController) AdminUpdateStatus(ctx echo.Context) error {
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}

	var req struct {
		Status string  `json:"status"`
		Notes  *string `json:"notes"`
	}
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid request body")
	}
	if req.Status == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "status は必須です")
	}

	// 担当校を持つ管理者(先生)が他校の生徒の選考ステータスを書き換えられないようにする(#1157)
	ownerSchoolID, err := c.appService.OwnerSchoolID(id)
	if errors.Is(err, repository.ErrNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "応募データが見つかりません")
	} else if err != nil {
		// DB障害を404で隠すとログも残らず追跡できない
		return httpapi.InternalError(err)
	}
	if err := httpapi.EnsureAdminSchoolAccess(ctx, c.schools, ownerSchoolID); err != nil {
		return err
	}

	app, err := c.appService.UpdateStatus(id, 0, req.Status, req.Notes, true)
	if err != nil {
		return mapApplicationError(err)
	}

	return ctx.JSON(http.StatusOK, map[string]any{
		"id":     app.ID,
		"status": app.Status,
		"notes":  app.Notes,
	})
}

// Withdraw POST /api/applications/{id}/withdraw - ユーザーによる選考辞退（§10.3）
func (c *ApplicationController) Withdraw(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "認証が必要です")
	}
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}

	app, err := c.appService.Withdraw(id, userID, false)
	if err != nil {
		return mapApplicationError(err)
	}

	return ctx.JSON(http.StatusOK, map[string]any{
		"id":     app.ID,
		"status": app.Status,
	})
}

// Accept POST /api/applications/{id}/accept - ユーザーによる内定承諾（§10.4）
func (c *ApplicationController) Accept(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "認証が必要です")
	}
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}

	app, err := c.appService.Accept(id, userID, false)
	if err != nil {
		return mapApplicationError(err)
	}

	return ctx.JSON(http.StatusOK, map[string]any{
		"id":     app.ID,
		"status": app.Status,
	})
}

// AdminList GET /api/admin/applications - 管理者による選考一覧取得。
// user_id / company_id / status クエリパラメータで絞り込める（§10.5）。
func (c *ApplicationController) AdminList(ctx echo.Context) error {
	var userID, companyID uint
	if v := ctx.QueryParam("user_id"); v != "" {
		id, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "invalid user_id")
		}
		userID = uint(id)
	}
	if v := ctx.QueryParam("company_id"); v != "" {
		id, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "invalid company_id")
		}
		companyID = uint(id)
	}
	status := ctx.QueryParam("status")

	// 担当校スコープ(#1157)。EchoAdminSchoolScope 未適用のルートからは fail-closed で拒否する。
	schoolID, err := httpapi.AdminSchoolFilter(ctx)
	if err != nil {
		return err
	}

	q, err := httpapi.NameQuery(ctx, "q")
	if err != nil {
		return err
	}
	apps, total, err := c.appService.ListForAdmin(userID, companyID, status, schoolID, q, applicationListLimit(ctx), httpapi.IntQuery(ctx, "offset", 0))
	if err != nil {
		return httpapi.InternalError(err)
	}
	return jsonAdminApplicationList(ctx, apps, total, true)
}

// HRList GET /api/hr/applications?company_id= - 企業オーナー向け応募一覧（#1083）
func (c *ApplicationController) HRList(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "認証が必要です")
	}
	companyID, err := httpapi.RequiredUintQuery(ctx, "company_id")
	if err != nil {
		return err
	}
	status := ctx.QueryParam("status")
	apps, total, err := c.appService.ListForOwner(userID, companyID, status, applicationListLimit(ctx), httpapi.IntQuery(ctx, "offset", 0))
	if err != nil {
		if errors.Is(err, shared.ErrForbidden) {
			return echo.NewHTTPError(http.StatusForbidden, "企業の所有権がありません")
		}
		return httpapi.InternalError(err)
	}
	return jsonAdminApplicationList(ctx, apps, total, false)
}

// HRUpdateStatus PATCH /api/hr/applications/:id/status - 企業オーナーによる選考ステータス更新（#1083）
func (c *ApplicationController) HRUpdateStatus(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "認証が必要です")
	}
	id, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	var req struct {
		Status string  `json:"status"`
		Notes  *string `json:"notes"`
	}
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid request body")
	}
	if req.Status == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "status は必須です")
	}
	app, err := c.appService.UpdateStatusAsOwner(id, userID, req.Status, req.Notes)
	if err != nil {
		if errors.Is(err, shared.ErrForbidden) {
			return echo.NewHTTPError(http.StatusForbidden, "企業の所有権がありません")
		}
		return mapApplicationError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{
		"id":     app.ID,
		"status": app.Status,
		"notes":  app.Notes,
	})
}

// applicationListLimit は応募一覧(admin/hr)の取得件数。既定50、上限は MaxListLimit（SOCAIAGENT-739）。
func applicationListLimit(ctx echo.Context) int {
	return httpapi.LimitQuery(ctx, "limit", 50)
}

// jsonAdminApplicationList の total は条件に合う総件数（返した件数ではない）。
// withStudentName が true のときだけ学生の氏名・メールを返す。管理者の一覧だけが true で、企業オーナー向けは false。
func jsonAdminApplicationList(ctx echo.Context, apps []*models.UserApplicationStatus, total int64, withStudentName bool) error {
	type AdminAppResponse struct {
		ID           uint   `json:"id"`
		UserID       uint   `json:"user_id"`
		CompanyID    uint   `json:"company_id"`
		CompanyName  string `json:"company_name"`
		StudentName  string `json:"user_name,omitempty"`
		StudentEmail string `json:"user_email,omitempty"`
		Status       string `json:"status"`
		Notes        string `json:"notes"`
		AppliedAt    any    `json:"applied_at"`
	}

	resp := make([]AdminAppResponse, len(apps))
	for i, app := range apps {
		name := app.Company.Name
		resp[i] = AdminAppResponse{
			ID:          app.ID,
			UserID:      app.UserID,
			CompanyID:   app.CompanyID,
			CompanyName: name,
			Status:      app.Status,
			Notes:       app.Notes,
			AppliedAt:   app.AppliedAt,
		}
		if withStudentName {
			resp[i].StudentName = app.User.Name
			resp[i].StudentEmail = app.User.Email
		}
	}

	return ctx.JSON(http.StatusOK, map[string]any{
		"applications": resp,
		"total":        total,
	})
}

// List GET /api/applications - 認証ユーザーの応募一覧取得
func (c *ApplicationController) List(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "認証が必要です")
	}

	apps, err := c.appService.GetApplicationsByUser(userID)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "データ取得エラー")
	}

	type AppResponse struct {
		ID              uint   `json:"id"`
		CompanyID       uint   `json:"company_id"`
		CompanyName     string `json:"company_name"`
		CompanyIndustry string `json:"company_industry"`
		MatchID         uint   `json:"match_id"`
		Status          string `json:"status"`
		Notes           string `json:"notes"`
		AppliedAt       any    `json:"applied_at"`
		StatusUpdatedAt any    `json:"status_updated_at"`
		// Interviews は本選考の面接の予定と参加リンク（SOCAIAGENT-911）。終わった選考の分は含まない。
		Interviews []models.SelectionInterview `json:"interviews"`
	}

	interviews := map[uint][]models.SelectionInterview{}
	if c.interviews != nil {
		interviews, err = c.interviews.InterviewsForStudent(ctx.Request().Context(), userID, apps)
		if err != nil {
			return httpapi.InternalError(err)
		}
	}

	now := time.Now()
	resp := make([]AppResponse, len(apps))
	for i, app := range apps {
		name := app.Company.Name
		industry := app.Company.Industry
		// 公開日時前の不採用は、不合格にする前の状態を見せる（SOCAIAGENT-911）
		status, statusUpdatedAt := app.StatusForStudent(now)
		resp[i] = AppResponse{
			ID:              app.ID,
			CompanyID:       app.CompanyID,
			CompanyName:     name,
			CompanyIndustry: industry,
			MatchID:         app.MatchID,
			Status:          status,
			Notes:           app.Notes,
			AppliedAt:       app.AppliedAt,
			StatusUpdatedAt: statusUpdatedAt,
			Interviews:      interviews[app.ID],
		}
		if resp[i].Interviews == nil {
			resp[i].Interviews = []models.SelectionInterview{}
		}
	}

	return ctx.JSON(http.StatusOK, map[string]any{
		"applications": resp,
		"total":        len(resp),
	})
}

// GetCorrelation GET /api/applications/correlation?company_id=X - 相関分析データ取得
func (c *ApplicationController) GetCorrelation(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "認証が必要です")
	}

	companyIDStr := ctx.QueryParam("company_id")
	var companyID uint
	if companyIDStr != "" {
		id, err := strconv.ParseUint(companyIDStr, 10, 64)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "invalid company_id")
		}
		companyID = uint(id)
	}

	data, err := c.appService.GetCorrelation(userID, companyID)
	if err != nil {
		if errors.Is(err, shared.ErrForbidden) {
			return echo.NewHTTPError(http.StatusForbidden, "相関データの参照権限がありません")
		}
		return echo.NewHTTPError(http.StatusInternalServerError, "相関データ取得エラー")
	}

	return ctx.JSON(http.StatusOK, map[string]any{
		"correlation": data,
		"total":       len(data),
	})
}

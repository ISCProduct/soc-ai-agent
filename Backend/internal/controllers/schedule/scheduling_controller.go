package schedule

// 面接の日程調整（SOCAIAGENT-923）。
//
// 企業側: 面接官の空き時間から候補を作る・面接を入れてよい時間帯を設定する。company_id は JWT 由来の値だけを使う。
// 学生側: リンクのトークンで候補を見て選ぶ。トークンは応募した学生本人のセッションでしか使えない。

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/services/calendar"
	"Backend/internal/services/shared"

	"github.com/labstack/echo/v4"
)

type schedulingService interface {
	Create(ctx context.Context, companyID, requesterID, applicationID uint, in calendar.CreateInput) (*calendar.RequestView, error)
	Latest(ctx context.Context, companyID, applicationID uint) (*calendar.RequestView, error)
	Interviewers(ctx context.Context, companyID uint) ([]calendar.InterviewerOption, error)
	Hours(ctx context.Context, companyID uint) (*calendar.HoursSetting, error)
	SaveHours(ctx context.Context, companyID uint, in calendar.HoursSetting) (*calendar.HoursSetting, error)
	ForStudent(ctx context.Context, userID uint, token string) (*calendar.StudentView, error)
	Confirm(ctx context.Context, userID uint, token string, slotID uint) (*calendar.StudentView, error)
}

type SchedulingController struct {
	svc schedulingService
}

func NewSchedulingController(svc schedulingService) *SchedulingController {
	return &SchedulingController{svc: svc}
}

// message は「コード: 文面」の文面だけを返す。
func message(err, code error) string {
	return strings.TrimPrefix(err.Error(), code.Error()+": ")
}

func mapSchedulingError(err error) error {
	switch {
	case errors.Is(err, shared.ErrForbidden):
		return httpapi.NewAPIError(http.StatusForbidden, httpapi.ErrCodeForbidden, "この応募を操作する権限がありません")
	case errors.Is(err, calendar.ErrSchedulingNotFound):
		return httpapi.NewAPIError(http.StatusNotFound, httpapi.ErrCodeNotFound, "日程調整が見つかりません。届いたリンクと、ログインしているアカウントを確認してください")
	case errors.Is(err, calendar.ErrSchedulingInvalid):
		return httpapi.NewAPIError(http.StatusUnprocessableEntity, httpapi.ErrCodeValidationError, message(err, calendar.ErrSchedulingInvalid))
	case errors.Is(err, calendar.ErrSlotTaken):
		return httpapi.NewAPIError(http.StatusConflict, httpapi.ErrCodeConflict, message(err, calendar.ErrSlotTaken))
	case errors.Is(err, calendar.ErrSchedulingClosed):
		return httpapi.NewAPIError(http.StatusConflict, httpapi.ErrCodeConflict, message(err, calendar.ErrSchedulingClosed))
	case errors.Is(err, calendar.ErrCalendarUnavailable):
		return httpapi.NewAPIError(http.StatusBadGateway, httpapi.ErrCodeBadGateway, message(err, calendar.ErrCalendarUnavailable))
	case errors.Is(err, calendar.ErrNotConfigured):
		return httpapi.NewAPIError(http.StatusServiceUnavailable, httpapi.ErrCodeServiceUnavail, "カレンダー連携は現在利用できません")
	}
	return httpapi.InternalError(err)
}

// companyIDs は企業トークン由来の企業 ID と面接官 ID。ownerOnly なら owner 以外を 403 にする。
func companyIDs(ctx echo.Context, ownerOnly bool) (uint, uint, error) {
	rctx := ctx.Request().Context()
	companyID, ok1 := middleware.CompanyIDFromContext(rctx)
	userID, ok2 := middleware.CompanyUserIDFromContext(rctx)
	if !ok1 || !ok2 || companyID == 0 || userID == 0 {
		return 0, 0, httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	if ownerOnly && !middleware.CompanyUserIsOwner(rctx) {
		return 0, 0, httpapi.NewAPIError(http.StatusForbidden, httpapi.ErrCodeForbidden, "この操作は管理者のみ行えます")
	}
	return companyID, userID, nil
}

type createSchedulingBody struct {
	Stage          string    `json:"stage"`
	DurationMin    int       `json:"duration_min"`
	WindowFrom     time.Time `json:"window_from"`
	WindowTo       time.Time `json:"window_to"`
	InterviewerIDs []uint    `json:"interviewer_ids"`
}

// Create POST /api/company-portal/applications/:id/scheduling
// 面接官全員の空き時間から候補を作り、学生に知らせる。owner のみ（面接の設定と同じ）。
func (c *SchedulingController) Create(ctx echo.Context) error {
	companyID, userID, err := companyIDs(ctx, true)
	if err != nil {
		return err
	}
	appID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	var body createSchedulingBody
	if err := ctx.Bind(&body); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}
	v, err := c.svc.Create(ctx.Request().Context(), companyID, userID, appID, calendar.CreateInput{
		Stage: strings.TrimSpace(body.Stage), DurationMin: body.DurationMin,
		WindowFrom: body.WindowFrom, WindowTo: body.WindowTo, InterviewerIDs: body.InterviewerIDs,
	})
	if err != nil {
		return mapSchedulingError(err)
	}
	return ctx.JSON(http.StatusCreated, v)
}

// Latest GET /api/company-portal/applications/:id/scheduling
// 応募の最新の日程調整を返す。無ければ {"request": null}。
func (c *SchedulingController) Latest(ctx echo.Context) error {
	companyID, _, err := companyIDs(ctx, false)
	if err != nil {
		return err
	}
	appID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return err
	}
	v, err := c.svc.Latest(ctx.Request().Context(), companyID, appID)
	if err != nil {
		return mapSchedulingError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{"request": v})
}

// Interviewers GET /api/company-portal/scheduling/interviewers
func (c *SchedulingController) Interviewers(ctx echo.Context) error {
	companyID, _, err := companyIDs(ctx, false)
	if err != nil {
		return err
	}
	list, err := c.svc.Interviewers(ctx.Request().Context(), companyID)
	if err != nil {
		return mapSchedulingError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{"interviewers": list})
}

// Hours GET /api/company-portal/scheduling/hours
func (c *SchedulingController) Hours(ctx echo.Context) error {
	companyID, _, err := companyIDs(ctx, false)
	if err != nil {
		return err
	}
	h, err := c.svc.Hours(ctx.Request().Context(), companyID)
	if err != nil {
		return mapSchedulingError(err)
	}
	return ctx.JSON(http.StatusOK, h)
}

// SaveHours PATCH /api/company-portal/scheduling/hours（owner のみ。企業ポータルのプロキシは PUT を通さない）
func (c *SchedulingController) SaveHours(ctx echo.Context) error {
	companyID, _, err := companyIDs(ctx, true)
	if err != nil {
		return err
	}
	var body calendar.HoursSetting
	if err := ctx.Bind(&body); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}
	h, err := c.svc.SaveHours(ctx.Request().Context(), companyID, body)
	if err != nil {
		return mapSchedulingError(err)
	}
	return ctx.JSON(http.StatusOK, h)
}

// ForStudent GET /api/scheduling/:token（学生のセッション）
func (c *SchedulingController) ForStudent(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	ctx.Response().Header().Set("Cache-Control", "no-store")
	v, err := c.svc.ForStudent(ctx.Request().Context(), userID, ctx.Param("token"))
	if err != nil {
		return mapSchedulingError(err)
	}
	return ctx.JSON(http.StatusOK, v)
}

type confirmBody struct {
	SlotID uint `json:"slot_id"`
}

// Confirm POST /api/scheduling/:token/confirm（学生のセッション）。埋まっていれば 409。
func (c *SchedulingController) Confirm(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	var body confirmBody
	if err := ctx.Bind(&body); err != nil || body.SlotID == 0 {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "slot_id は必須です")
	}
	v, err := c.svc.Confirm(ctx.Request().Context(), userID, ctx.Param("token"), body.SlotID)
	if err != nil {
		return mapSchedulingError(err)
	}
	return ctx.JSON(http.StatusOK, v)
}

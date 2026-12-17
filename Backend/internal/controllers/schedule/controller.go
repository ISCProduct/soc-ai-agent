package schedule

import (
	"Backend/domain/repository"
	"Backend/internal/controllers/httpapi"
	"Backend/internal/services/interfaces"
	schedulesvc "Backend/internal/services/schedule"
	"Backend/internal/services/shared"
	"errors"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
)

type ScheduleController struct {
	service interfaces.ScheduleService
}

func NewScheduleController(service interfaces.ScheduleService) *ScheduleController {
	return &ScheduleController{service: service}
}

type scheduleRequest struct {
	CompanyName string `json:"company_name"`
	Stage       string `json:"stage"`
	Title       string `json:"title"`
	ScheduledAt string `json:"scheduled_at"`
	Notes       string `json:"notes"`
}

// scheduleUpdateRequest は更新用。title・notes は、キーが無い（または null）のと "" を区別するためポインタで受ける。
// nil なら変えず、"" なら空にする（SOCAIAGENT-777）
type scheduleUpdateRequest struct {
	CompanyName string  `json:"company_name"`
	Stage       string  `json:"stage"`
	Title       *string `json:"title"`
	ScheduledAt string  `json:"scheduled_at"`
	Notes       *string `json:"notes"`
}

// List GET /api/schedule
func (c *ScheduleController) List(ctx echo.Context) error {
	userID, err := echoScheduleUserID(ctx)
	if err != nil {
		return err
	}
	events, err := c.service.List(userID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, events)
}

// Create POST /api/schedule
func (c *ScheduleController) Create(ctx echo.Context) error {
	userID, err := echoScheduleUserID(ctx)
	if err != nil {
		return err
	}
	var req scheduleRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid request body")
	}
	scheduledAt, err := time.Parse(time.RFC3339, req.ScheduledAt)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid scheduled_at format (RFC3339 expected)")
	}
	event, err := c.service.Create(userID, req.CompanyName, req.Stage, req.Title, scheduledAt, req.Notes)
	if err != nil {
		return scheduleCreateError(err)
	}
	return ctx.JSON(http.StatusCreated, event)
}

// Get GET /api/schedule/:id
func (c *ScheduleController) Get(ctx echo.Context) error {
	userID, err := echoScheduleUserID(ctx)
	if err != nil {
		return err
	}
	eventID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid event id")
	}
	event, err := c.service.Get(userID, eventID)
	if err != nil {
		return scheduleOpError(err)
	}
	return ctx.JSON(http.StatusOK, event)
}

// Update PUT /api/schedule/:id
func (c *ScheduleController) Update(ctx echo.Context) error {
	userID, err := echoScheduleUserID(ctx)
	if err != nil {
		return err
	}
	eventID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid event id")
	}
	var req scheduleUpdateRequest
	if err := ctx.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "Invalid request body")
	}
	var scheduledAt time.Time
	if req.ScheduledAt != "" {
		scheduledAt, err = time.Parse(time.RFC3339, req.ScheduledAt)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "Invalid scheduled_at format (RFC3339 expected)")
		}
	}
	event, err := c.service.Update(userID, eventID, req.CompanyName, req.Stage, req.Title, scheduledAt, req.Notes)
	if err != nil {
		return scheduleUpdateError(err)
	}
	return ctx.JSON(http.StatusOK, event)
}

// Delete DELETE /api/schedule/:id
func (c *ScheduleController) Delete(ctx echo.Context) error {
	userID, err := echoScheduleUserID(ctx)
	if err != nil {
		return err
	}
	eventID, err := httpapi.UintParam(ctx, "id")
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid event id")
	}
	if err := c.service.Delete(userID, eventID); err != nil {
		return scheduleOpError(err)
	}
	return ctx.NoContent(http.StatusNoContent)
}

// ExportICS GET /api/schedule/export/ics
func (c *ScheduleController) ExportICS(ctx echo.Context) error {
	userID, err := echoScheduleUserID(ctx)
	if err != nil {
		return err
	}
	ics, err := c.service.ExportICS(userID)
	if err != nil {
		return httpapi.InternalError(err)
	}
	ctx.Response().Header().Set("Content-Type", "text/calendar; charset=utf-8")
	ctx.Response().Header().Set("Content-Disposition", "attachment; filename=\"schedule.ics\"")
	return ctx.String(http.StatusOK, ics)
}

// echoScheduleUserID は認証済みユーザーID(JWT検証済み、EchoUserAuth経由)を取得する。
// クライアント指定のuser_idクエリパラメータは信用しない(#983: 以前はここが未検証で
// 任意ユーザーの予定にアクセスできた)。
func echoScheduleUserID(ctx echo.Context) (uint, error) {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return 0, echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
	}
	return userID, nil
}

func mapScheduleServiceError(err error) *echo.HTTPError {
	if err == nil {
		return nil
	}
	if errors.Is(err, shared.ErrForbidden) {
		return echo.NewHTTPError(http.StatusForbidden, "Forbidden")
	}
	if errors.Is(err, repository.ErrNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "not found")
	}
	return nil
}

// scheduleOpError は予定の取得・更新・削除のエラーを HTTP に写す（SOCAIAGENT-776）。
// 403 他人の予定／404 存在しない／500 それ以外（DB 障害など。本文に内部の文言を出さずログに残す）。
// 以前は DB 障害も 404 や 400 にして、本文にエラー文を出していた。
func scheduleOpError(err error) error {
	if mapped := mapScheduleServiceError(err); mapped != nil {
		return mapped
	}
	return httpapi.InternalError(err)
}

// scheduleCreateError は予定の作成のエラーを HTTP に写す（SOCAIAGENT-840）。
// 400: 入力エラー（company_name・scheduled_at が無い。本文は今までどおり）／500: それ以外（DB 障害など。本文に内部の文言を出さずログに残す）。
// 以前は入力エラー以外も 400 にして、本文に内部のエラー文を出していた。
func scheduleCreateError(err error) error {
	if errors.Is(err, schedulesvc.ErrCompanyNameRequired) || errors.Is(err, schedulesvc.ErrScheduledAtRequired) {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	return scheduleUpdateError(err)
}

// scheduleUpdateError は予定の更新のエラーを HTTP に写す。
// 400: 一覧に無い選考段階・長すぎる文字列（SOCAIAGENT-972。以前は検査せず、長すぎると DB エラーの 500 になった）。
// それ以外は scheduleOpError と同じ。
func scheduleUpdateError(err error) error {
	if errors.Is(err, schedulesvc.ErrInvalidStage) || errors.Is(err, schedulesvc.ErrScheduleFieldTooLong) {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	return scheduleOpError(err)
}

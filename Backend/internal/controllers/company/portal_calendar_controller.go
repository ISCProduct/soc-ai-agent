package company

// 面接官のカレンダー連携（SOCAIAGENT-923）。
//
// 連携は面接官（company_users）本人のもの。owner に限らず、ログインしている本人だけが自分の連携を操作する。
// コールバックは学生の連携と同じ /api/google-calendar/callback に来る（schedule.GoogleCalendarController が振り分ける）。

import (
	"context"
	"errors"
	"net/http"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/services/calendar"

	"github.com/labstack/echo/v4"
)

type calendarConnections interface {
	Start(ctx context.Context, companyUserID uint, provider string) (string, error)
	Status(ctx context.Context, companyUserID uint) ([]calendar.ConnectionStatus, error)
	Disconnect(ctx context.Context, companyUserID uint, provider string) error
}

type CompanyPortalCalendarController struct {
	connections calendarConnections
}

func NewCompanyPortalCalendarController(connections calendarConnections) *CompanyPortalCalendarController {
	return &CompanyPortalCalendarController{connections: connections}
}

func calendarCompanyUserID(ctx echo.Context) (uint, error) {
	id, ok := middleware.CompanyUserIDFromContext(ctx.Request().Context())
	if !ok || id == 0 {
		return 0, httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}
	return id, nil
}

func mapCalendarError(err error) error {
	switch {
	case errors.Is(err, calendar.ErrUnsupportedProvider):
		return httpapi.NewAPIError(http.StatusNotFound, httpapi.ErrCodeNotFound, "このカレンダーとの連携には対応していません")
	case errors.Is(err, calendar.ErrNotConfigured):
		return httpapi.NewAPIError(http.StatusServiceUnavailable, httpapi.ErrCodeServiceUnavail, "カレンダー連携は現在利用できません")
	}
	return httpapi.InternalError(err)
}

// Connections GET /api/company-portal/calendar/connections
// ログイン中の面接官本人の連携状態をプロバイダごとに返す。
func (c *CompanyPortalCalendarController) Connections(ctx echo.Context) error {
	uid, err := calendarCompanyUserID(ctx)
	if err != nil {
		return err
	}
	list, err := c.connections.Status(ctx.Request().Context(), uid)
	if err != nil {
		return mapCalendarError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]any{"connections": list})
}

// Start GET /api/company-portal/calendar/oauth/:provider/start
// 連携を始め、同意画面の URL を JSON で返す（FE が window.location へ入れる）。
func (c *CompanyPortalCalendarController) Start(ctx echo.Context) error {
	uid, err := calendarCompanyUserID(ctx)
	if err != nil {
		return err
	}
	url, err := c.connections.Start(ctx.Request().Context(), uid, ctx.Param("provider"))
	if err != nil {
		return mapCalendarError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]string{"auth_url": url})
}

// Disconnect DELETE /api/company-portal/calendar/connections/:provider
// 連携を解除し、保存していた refresh token を消す。
func (c *CompanyPortalCalendarController) Disconnect(ctx echo.Context) error {
	uid, err := calendarCompanyUserID(ctx)
	if err != nil {
		return err
	}
	if err := c.connections.Disconnect(ctx.Request().Context(), uid, ctx.Param("provider")); err != nil {
		return mapCalendarError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]string{"status": "disconnected"})
}

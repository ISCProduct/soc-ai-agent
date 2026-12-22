package schedule

import (
	"Backend/internal/config"
	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/services/calendar"
	"Backend/internal/services/schedule"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
)

type GoogleCalendarController struct {
	calendarSync *schedule.CalendarSyncService
	company      companyCalendarCallback
}

// companyCalendarCallback は企業の面接官の連携のコールバック（*calendar.ConnectionService が満たす。SOCAIAGENT-923）。
type companyCalendarCallback interface {
	HandleCallback(ctx context.Context, state, code string) error
}

// SetCompanyCallback は企業の連携のコールバックの処理を注入する。
// Google Cloud のリダイレクト URI を増やさないため、企業の連携も同じコールバックを使い、state で振り分ける。
func (c *GoogleCalendarController) SetCompanyCallback(company companyCalendarCallback) {
	c.company = company
}

func NewGoogleCalendarController(calendarSync *schedule.CalendarSyncService) *GoogleCalendarController {
	return &GoogleCalendarController{calendarSync: calendarSync}
}

// ConnectStart GET /api/google-calendar/connect
// Googleカレンダー連携のOAuth認証を開始する（ユーザー認証必須）。
// Accept: application/json の場合は URL を JSON で返す（フロント側で window.location.href をセットするため）。
//
// FE(Next.jsプロキシ) ≠ Backend オリジンの本番では、Cookieに頼るstate検証は
// コールバック（Googleから直接Backendへ）まで届かず壊れるため、ユーザーIDと
// タイムスタンプを署名付きstateパラメータ自体に埋め込む（Cookie不要）。
func (c *GoogleCalendarController) ConnectStart(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "unauthorized")
	}

	state, err := middleware.GenerateSignedState(fmt.Sprintf("%d", userID))
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to generate state")
	}

	authURL := c.calendarSync.GetAuthURL(state)

	accept := ctx.Request().Header.Get("Accept")
	if strings.Contains(accept, "application/json") {
		return ctx.JSON(http.StatusOK, map[string]string{"auth_url": authURL})
	}
	return ctx.Redirect(http.StatusTemporaryRedirect, authURL)
}

// ConnectCallback GET /api/google-calendar/callback
// GoogleカレンダーOAuthコールバック処理。
func (c *GoogleCalendarController) ConnectCallback(ctx echo.Context) error {
	// 企業の連携の state は "company:" で始まる（署名・期限・使い捨ての検証は企業側の処理で行う）。
	// 期限切れでも企業ポータルへ戻すため、検証の前に振り分ける。
	if calendar.IsCompanyStatePayload(ctx.QueryParam("state")) {
		return c.companyCallback(ctx)
	}
	userIDStr, ok := middleware.VerifySignedState(ctx.QueryParam("state"))
	if !ok {
		log.Printf("[GoogleCalendar] callback: invalid or expired state")
		return ctx.Redirect(http.StatusTemporaryRedirect, config.AppURL()+"/profile?calendar_error=auth_failed")
	}

	code := ctx.QueryParam("code")
	if code == "" {
		return ctx.Redirect(http.StatusTemporaryRedirect, config.AppURL()+"/profile?calendar_error=no_code")
	}

	uid64, err := strconv.ParseUint(userIDStr, 10, 64)
	if err != nil {
		return ctx.Redirect(http.StatusTemporaryRedirect, config.AppURL()+"/profile?calendar_error=invalid_user")
	}
	userID := uint(uid64)

	if err := c.calendarSync.ExchangeAndSave(ctx.Request().Context(), userID, code); err != nil {
		log.Printf("[GoogleCalendar] ExchangeAndSave error for user %d: %v", userID, err)
		return ctx.Redirect(http.StatusTemporaryRedirect, config.AppURL()+"/profile?calendar_error=save_failed")
	}

	return ctx.Redirect(http.StatusTemporaryRedirect, config.AppURL()+"/profile?calendar_connected=1")
}

// Status GET /api/google-calendar/status
// Googleカレンダー連携状態を返す（ユーザー認証必須）。
func (c *GoogleCalendarController) Status(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "unauthorized")
	}
	connected := c.calendarSync.IsConnected(userID)
	return ctx.JSON(http.StatusOK, map[string]bool{"connected": connected})
}

// Disconnect DELETE /api/google-calendar/disconnect
// Googleカレンダー連携を解除する（ユーザー認証必須）。
func (c *GoogleCalendarController) Disconnect(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized, "unauthorized")
	}
	if err := c.calendarSync.Disconnect(userID); err != nil {
		return httpapi.InternalError(err)
	}
	return ctx.JSON(http.StatusOK, map[string]string{"status": "disconnected"})
}

// companyCallback は企業の面接官の連携のコールバック。結果は企業ポータルの設定画面へクエリで返す。
func (c *GoogleCalendarController) companyCallback(ctx echo.Context) error {
	back := config.AppURL() + "/company-portal/settings"
	if c.company == nil {
		return ctx.Redirect(http.StatusTemporaryRedirect, back+"?calendar_error=unavailable")
	}
	err := c.company.HandleCallback(ctx.Request().Context(), ctx.QueryParam("state"), ctx.QueryParam("code"))
	if err == nil {
		return ctx.Redirect(http.StatusTemporaryRedirect, back+"?calendar_connected=google")
	}
	code := "save_failed"
	switch {
	case errors.Is(err, calendar.ErrInvalidState):
		code = "auth_failed"
	case errors.Is(err, calendar.ErrAuthDenied):
		code = "denied"
	case errors.Is(err, calendar.ErrScopeMissing):
		code = "scope_missing"
	case errors.Is(err, calendar.ErrNoRefreshToken):
		code = "no_refresh_token"
	}
	// エラーの本文に認可コードやトークンは含まれない（oauth2 の RetrieveError は応答の本文を持つが、トークンは返っていない）。
	log.Printf("[CompanyCalendar] callback failed code=%s: %v", code, err)
	return ctx.Redirect(http.StatusTemporaryRedirect, back+"?calendar_error="+code)
}

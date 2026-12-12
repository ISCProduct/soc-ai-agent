package routes

import (
	"net/http"

	contactcontrollers "Backend/internal/controllers/contact"
	"Backend/internal/middleware"
	"Backend/internal/services/auth"

	"github.com/labstack/echo/v4"
	echomw "github.com/labstack/echo/v4/middleware"
)

// SetupContactRoutes はお問い合わせフォームの経路（SOCAIAGENT-895）。
// 未ログインでも送れる。ログイン中ならユーザー ID を紐づけるため任意認証を掛ける。
// 送るたびに運営へメールが飛ぶので、IP 単位で制限する。
func SetupContactRoutes(api *echo.Group, controller *contactcontrollers.Controller, userSecret string, access auth.UserAccessGuard, orgs OrganizationIDResolver) {
	api.POST("/contact", controller.Submit, echoContactRateLimit(), echomw.BodyLimit("64K"), EchoOptionalUserAuth(userSecret, access, orgs))
}

func echoContactRateLimit() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if !middleware.ContactRateLimiter.Allow(middleware.GetClientIP(c.Request())) {
				return echo.NewHTTPError(http.StatusTooManyRequests, "Too Many Requests: 送信回数の上限に達しました。しばらく待ってから再試行してください。")
			}
			return next(c)
		}
	}
}

package routes

import (
	"net/http"
	"net/netip"

	contactcontrollers "Backend/internal/controllers/contact"
	"Backend/internal/middleware"
	"Backend/internal/services/auth"

	"github.com/labstack/echo/v4"
	echomw "github.com/labstack/echo/v4/middleware"
)

// SetupContactRoutes はお問い合わせフォームの経路（SOCAIAGENT-895）。
// 未ログインでも送れる。ログイン中ならユーザー ID を紐づけるため任意認証を掛ける。
// 組織解決は掛けない（所属なし・無効組織でも本人識別だけ残す。90日削除の対象から外すため）。
// 送るたびに保存して運営へメールが飛ぶので、保存より前に IP 単位と全体の上限で止める。
func SetupContactRoutes(api *echo.Group, controller *contactcontrollers.Controller, userSecret string, access auth.UserAccessGuard) {
	api.POST("/contact", controller.Submit, echoContactRateLimit(), echomw.BodyLimit("64K"), EchoOptionalUserAuth(userSecret, access))
}

func echoContactRateLimit() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			// IP を変えながら送られても DB と運営の受信箱が溢れないよう、全体の上限も掛ける（キーは "global" 固定）
			if !middleware.ContactRateLimiter.Allow(contactRateKey(middleware.GetClientIP(c.Request()))) || !middleware.ContactGlobalRateLimiter.Allow("global") {
				return echo.NewHTTPError(http.StatusTooManyRequests, "Too Many Requests: 送信回数の上限に達しました。しばらく待ってから再試行してください。")
			}
			return next(c)
		}
	}
}

// contactRateKey は IP 上限のキー。IPv6 は利用者1人が /64 を持つのが普通なので /64 に丸める
// （末尾を変えるだけで枠が増えないように）。IPv4・読めない値はそのまま。
func contactRateKey(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.Is6() || addr.Is4In6() {
		return ip
	}
	p, err := addr.WithZone("").Prefix(64)
	if err != nil {
		return ip
	}
	return p.String()
}

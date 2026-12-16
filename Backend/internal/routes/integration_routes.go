package routes

import (
	admincontrollers "Backend/internal/controllers/admin"
	integrationcontrollers "Backend/internal/controllers/integration"
	"Backend/internal/middleware"
	"Backend/internal/repositories"
	"Backend/internal/services/integration"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
)

// SetupIntegrationRoutes は学校向け外部 API と、その認証情報の管理 API を登録する（SOCAIAGENT-857）。
//
//   - 外部 API（/api/integrations/*）: enabled=false（INTEGRATION_API_ENABLED 未設定）の間は全て 404。
//     /oauth/token 以外は EchoIntegrationAuth の下に置き、学校は認証情報からだけ決める。
//   - 管理 API（/api/admin/integrations/*）: EchoAdminAuth の下。担当校の判定はコントローラで行う。
//     外部 API を閉じていても、導入前に認証情報を用意できるよう開けておく。
//
// SetupAdminRoutes の外に置くので、admin_routes の分類表には載らない（consultation_routes と同じ）。
func SetupIntegrationRoutes(
	api *echo.Group,
	enabled bool,
	svc *integration.Service,
	c *integrationcontrollers.Controller,
	adminController *admincontrollers.AdminIntegrationClientController,
	userRepo *repositories.UserRepository,
	adminSecret string,
) {
	ext := api.Group("/integrations", echoIntegrationEnabled(enabled))
	ext.POST("/oauth/token", c.Token)

	v1 := ext.Group("/v1", EchoIntegrationAuth(svc))
	v1.GET("/companies", c.Companies, EchoRequireIntegrationScope(integration.ScopeCompaniesRead))

	adm := api.Group("/admin/integrations", EchoAdminAuth(userRepo, adminSecret))
	adm.GET("/clients", adminController.List)
	adm.POST("/clients", adminController.Create)
	adm.POST("/clients/:id/revoke", adminController.Revoke)
}

// echoIntegrationEnabled は外部 API 全体を feature flag で閉じる。閉じている間は存在しない扱い（404）。
func echoIntegrationEnabled(enabled bool) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if !enabled {
				return echo.ErrNotFound
			}
			return next(c)
		}
	}
}

// EchoIntegrationAuth は外部 API の認証ミドルウェア（SOCAIAGENT-857）。
//
// `Authorization: Bearer <token>`（/oauth/token で発行）か `X-API-Key` を受け、
// 認証したクライアント（client_id・school_id・scopes）をコンテキストへ載せる。
// 停止済みのクライアントは期限内のトークンでも 401（毎回 DB で確認する）。
// 学生 JWT（X-User-Token）はここでは見ない。Bearer に学生 JWT を入れても鍵と aud が違うので 401。
// クライアントごとに流量制限を掛ける（超えたら 429）。
// トークン・API キーの値はログに出さない。
func EchoIntegrationAuth(svc *integration.Service) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ctx := c.Request().Context()
			var (
				principal *integration.Principal
				err       error
			)
			if token, ok := strings.CutPrefix(c.Request().Header.Get("Authorization"), "Bearer "); ok && token != "" {
				principal, err = svc.AuthenticateBearer(ctx, token)
			} else if key := c.Request().Header.Get("X-API-Key"); key != "" {
				principal, err = svc.AuthenticateAPIKey(ctx, key)
			} else {
				err = integration.ErrUnauthorized
			}
			switch {
			case errors.Is(err, integration.ErrUnauthorized):
				c.Response().Header().Set("WWW-Authenticate", `Bearer realm="integrations"`)
				return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
			case errors.Is(err, integration.ErrTokenUnavailable):
				return echo.NewHTTPError(http.StatusServiceUnavailable, "Service Unavailable: integration authentication not configured")
			case err != nil:
				log.Printf("[integration] authentication failed: %v", err)
				return echo.NewHTTPError(http.StatusInternalServerError, "Internal Server Error")
			}
			if !middleware.IntegrationRateLimiter.Allow("client:" + principal.ClientID) {
				return echo.NewHTTPError(http.StatusTooManyRequests, "Too Many Requests: リクエスト上限に達しました。しばらく待ってから再試行してください。")
			}
			c.SetRequest(c.Request().WithContext(integration.WithPrincipal(ctx, principal)))
			return next(c)
		}
	}
}

// EchoRequireIntegrationScope は権限（scope）を必須にする。足りなければ 403。EchoIntegrationAuth の後段に置く。
func EchoRequireIntegrationScope(scope string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			p, ok := integration.PrincipalFrom(c.Request().Context())
			if !ok {
				return echo.NewHTTPError(http.StatusUnauthorized, "Unauthorized")
			}
			if !p.HasScope(scope) {
				return echo.NewHTTPError(http.StatusForbidden, "insufficient scope: "+scope)
			}
			return next(c)
		}
	}
}

package routes

import (
	authcontrollers "Backend/internal/controllers/auth"
	"Backend/internal/repositories"

	"github.com/labstack/echo/v4"
	echomw "github.com/labstack/echo/v4/middleware"
)

// SetupSAMLRoutes は学校ごとの SAML ログインの経路（SOCAIAGENT-858）。
func SetupSAMLRoutes(api *echo.Group, c *authcontrollers.SAMLController, userRepo *repositories.UserRepository, adminSecret string) {
	// 「学校のメールアドレス」欄の振り分け（Microsoft / SAML。SOCAIAGENT-985）。認証不要。
	// 学園・学校の有無を探れる性質は既存の /auth/saml/lookup と同じなので、扱いもそろえる
	api.GET("/auth/school-login/lookup", c.SchoolLoginLookup)

	saml := api.Group("/auth/saml")
	saml.GET("/lookup", c.Lookup)
	saml.GET("/:school_id", c.SchoolOption)
	saml.GET("/:school_id/login", c.Login)
	saml.GET("/:school_id/metadata", c.Metadata)
	// IdP からの POST。応答は署名つきの XML で、ふつうは数十 KB に収まる
	saml.POST("/:school_id/acs", c.ACS, echomw.BodyLimit("1M"))

	// 設定はシステム管理者と、その学校を担当する学校の管理者（is_admin）。職員（staff）は 403。
	// 担当校かどうかはコントローラで確かめる（他の /admin/schools/:id と同じ）
	admin := api.Group("/admin", EchoAdminAuth(userRepo, adminSecret))
	requireAdmin := EchoRequireAdmin()
	admin.GET("/schools/:id/saml", c.GetConfig, requireAdmin)
	admin.PUT("/schools/:id/saml", c.PutConfig, requireAdmin, echomw.BodyLimit("1M"))
}

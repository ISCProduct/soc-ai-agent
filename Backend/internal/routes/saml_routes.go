package routes

import (
	authcontrollers "Backend/internal/controllers/auth"
	"Backend/internal/repositories"
	"Backend/internal/services/school"

	"github.com/labstack/echo/v4"
	echomw "github.com/labstack/echo/v4/middleware"
)

// SetupSAMLRoutes は学校ごとの SAML ログインの経路（SOCAIAGENT-858）。
func SetupSAMLRoutes(api *echo.Group, c *authcontrollers.SAMLController, userRepo *repositories.UserRepository, adminSecret string, schoolService *school.SchoolService) {
	saml := api.Group("/auth/saml")
	saml.GET("/lookup", c.Lookup)
	saml.GET("/:school_id", c.SchoolOption)
	saml.GET("/:school_id/login", c.Login)
	saml.GET("/:school_id/metadata", c.Metadata)
	// IdP からの POST。応答は署名つきの XML で、ふつうは数十 KB に収まる
	saml.POST("/:school_id/acs", c.ACS, echomw.BodyLimit("1M"))

	// 設定はシステム管理者だけ（担当校を持つ教員・学園側の管理者は 403）
	admin := api.Group("/admin", EchoAdminAuth(userRepo, adminSecret))
	platform := EchoRequirePlatformAdmin(schoolService)
	admin.GET("/schools/:id/saml", c.GetConfig, platform)
	admin.PUT("/schools/:id/saml", c.PutConfig, platform, echomw.BodyLimit("1M"))
}

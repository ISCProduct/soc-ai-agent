package routes

import (
	usercontrollers "Backend/internal/controllers/user"
	"Backend/internal/repositories"
	"Backend/internal/services/auth"

	"github.com/labstack/echo/v4"
	echomw "github.com/labstack/echo/v4/middleware"
)

// SetupTechnologyRoutes は技術のマスターと学生の技術登録（SOCAIAGENT-920）。
// マスターの検索は学生（技術登録）と企業（必須技術の設定）の両方が使う。
func SetupTechnologyRoutes(api *echo.Group, ctrl *usercontrollers.TechnologyController, userSecret string, access auth.UserAccessGuard, orgs OrganizationIDResolver, companySecret string, companyUsers *repositories.CompanyUserRepository) {
	userAuth := EchoUserAuth(userSecret, access, orgs)
	api.GET("/technologies", ctrl.List, echoUserOrCompanyAuth(userAuth, EchoCompanyAuth(companySecret, companyUsers)))
	api.GET("/users/me/technologies", ctrl.GetMine, userAuth)
	// 50件の本文は 2KB ほど。上限チェックの前に巨大な配列を読み込まないよう、本文の大きさを絞る。
	api.PUT("/users/me/technologies", ctrl.PutMine, userAuth, echomw.BodyLimit("8K"))
}

// echoUserOrCompanyAuth は X-User-Token があれば学生として、無ければ企業として認証する。
// どちらのトークンも無ければ企業側の認証が 401 を返す。
func echoUserOrCompanyAuth(user, company echo.MiddlewareFunc) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		viaUser, viaCompany := user(next), company(next)
		return func(c echo.Context) error {
			if c.Request().Header.Get("X-User-Token") != "" {
				return viaUser(c)
			}
			return viaCompany(c)
		}
	}
}

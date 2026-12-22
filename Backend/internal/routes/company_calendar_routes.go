package routes

import (
	companycontrollers "Backend/internal/controllers/company"
	"Backend/internal/repositories"

	"github.com/labstack/echo/v4"
)

// SetupCompanyCalendarRoutes は面接官のカレンダー連携（SOCAIAGENT-923）。
// 連携は面接官本人のものなので owner に限らない。審査前の企業でも自分のカレンダーは連携できる。
// コールバックは学生の連携と同じ /api/google-calendar/callback（google_calendar_routes.go）。
func SetupCompanyCalendarRoutes(api *echo.Group, controller *companycontrollers.CompanyPortalCalendarController, companySecret string, users *repositories.CompanyUserRepository) {
	cal := api.Group("/company-portal/calendar", EchoCompanyAuth(companySecret, users))
	cal.GET("/connections", controller.Connections)
	cal.DELETE("/connections/:provider", controller.Disconnect)
	cal.GET("/oauth/:provider/start", controller.Start)
	cal.POST("/oauth/complete", controller.Complete)
}

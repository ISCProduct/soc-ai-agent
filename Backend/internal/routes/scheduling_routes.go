package routes

import (
	schedulecontrollers "Backend/internal/controllers/schedule"
	"Backend/internal/repositories"
	"Backend/internal/services/auth"

	"github.com/labstack/echo/v4"
)

// SetupSchedulingRoutes は面接の日程調整（SOCAIAGENT-923）。
// 企業側は企業トークン（作成と時間帯の変更は owner のみ。コントローラ側で判定）、学生側は学生のセッション。
func SetupSchedulingRoutes(api *echo.Group, controller *schedulecontrollers.SchedulingController,
	companySecret string, users *repositories.CompanyUserRepository,
	userSecret string, access auth.UserAccessGuard, orgs OrganizationIDResolver,
) {
	company := api.Group("/company-portal", EchoCompanyAuth(companySecret, users))
	company.POST("/applications/:id/scheduling", controller.Create)
	company.GET("/applications/:id/scheduling", controller.Latest)
	company.GET("/scheduling/interviewers", controller.Interviewers)
	company.GET("/scheduling/hours", controller.Hours)
	company.PATCH("/scheduling/hours", controller.SaveHours)

	student := api.Group("/scheduling", EchoUserAuth(userSecret, access, orgs))
	student.GET("/:token", controller.ForStudent)
	student.POST("/:token/confirm", controller.Confirm)
}

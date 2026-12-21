package routes

import (
	resumecontrollers "Backend/internal/controllers/resume"
	"Backend/internal/repositories"
	"Backend/internal/services/auth"

	"github.com/labstack/echo/v4"
)

func SetupResumeShareRoutes(api *echo.Group, controller *resumecontrollers.ResumeShareController,
	userSecret string, access auth.UserAccessGuard, orgs OrganizationIDResolver,
	companySecret string, users *repositories.CompanyUserRepository, companies *repositories.CompanyRepository,
) {
	student := api.Group("/resume-shares", EchoUserAuth(userSecret, access, orgs))
	student.GET("", controller.List)
	student.POST("", controller.Create)
	student.GET("/documents", controller.Documents)
	student.DELETE("/:id", controller.Revoke)

	company := api.Group("/company-portal", EchoCompanyAuth(companySecret, users), EchoRequireVerifiedCompany(companies))
	company.GET("/applications/:id/resume", controller.ForApplication)
	company.GET("/students/:userID/resume", controller.ForStudent)
	company.GET("/resume-pdf", controller.PDF)
}

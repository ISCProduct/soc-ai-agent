package routes

import (
	companycontrollers "Backend/internal/controllers/company"
	"Backend/internal/repositories"
	"Backend/internal/services/school"

	"github.com/labstack/echo/v4"
)

// SetupCompanyEntryResendRoute は学校横断の招待メール再送をシステム管理者に限定する。
func SetupCompanyEntryResendRoute(api *echo.Group, controller *companycontrollers.CompanyEntryController, users *repositories.UserRepository, schools *school.SchoolService, adminSecret string) {
	api.POST("/admin/company-entry-submissions/:id/resend-email", controller.ResendEmail,
		EchoAdminAuth(users, adminSecret), EchoRequirePlatformAdmin(schools))
}

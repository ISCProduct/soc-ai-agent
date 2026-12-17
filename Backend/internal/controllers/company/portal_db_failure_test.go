package company

import (
	"net/http"
	"testing"

	"Backend/internal/controllers/testsupport"
	"Backend/internal/repositories"
	"Backend/internal/repositories/repotest"
	applicationsvc "Backend/internal/services/application"
	"Backend/internal/services/companyportal"

	"github.com/labstack/echo/v4"
)

// 企業ポータルで DB が落ちたら 500（SOCAIAGENT-967）。
// 存在しない ID と他社の ID を 403 にまとめる方針は変えないが、以前は DB 障害まで 403 にしていた。
func TestCompanyPortal_DB障害は500(t *testing.T) {
	db := repotest.ClosedDB(t)
	companyRepo := repositories.NewCompanyRepository(db)
	appCtrl := NewCompanyPortalApplicationController(
		applicationsvc.NewApplicationService(repositories.NewUserApplicationStatusRepository(db), repositories.NewUserCompanyMatchRepository(db), nil), nil, nil)
	jobCtrl := NewCompanyPortalJobController(companyportal.NewJobService(companyRepo))
	profileCtrl := NewCompanyPortalProfileController(companyportal.NewProfileService(companyRepo), nil)

	for _, tc := range []struct {
		name    string
		method  string
		path    string
		body    string
		withID  bool
		handler func(echo.Context) error
	}{
		{"応募のステータス更新", http.MethodPatch, "/applications/1", `{"status":"document_screening"}`, true, appCtrl.UpdateStatus},
		{"求人の更新", http.MethodPatch, "/jobs/1", `{"title":"エンジニア"}`, true, jobCtrl.Update},
		{"自社のプロフィール", http.MethodGet, "/company", "", false, profileCtrl.GetCompany},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := portalRequest(t, tc.method, tc.path, tc.body, 5, "owner")
			if tc.withID {
				c.SetParamNames("id")
				c.SetParamValues("1")
			}
			testsupport.AssertInternalError(t, tc.handler, c)
		})
	}
}

package company_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	companycontrollers "Backend/internal/controllers/company"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/repositories"
	"Backend/internal/repositories/repotest"
)

// 企業詳細の取得で DB が落ちたら 500（以前は 404 にしていた。SOCAIAGENT-967）。
func TestCompanyRelationController_GetCompanyByID_DB障害は500(t *testing.T) {
	db := repotest.ClosedDB(t)
	ctrl := companycontrollers.NewCompanyRelationController(repositories.NewCompanyQueryRepository(db), nil)
	ctx := testsupport.NewCtx(httptest.NewRequest(http.MethodGet, "/api/companies/1", nil), httptest.NewRecorder())
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertInternalError(t, ctrl.GetCompanyByID, ctx)
}

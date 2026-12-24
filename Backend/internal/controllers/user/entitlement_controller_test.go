package user_test

// EntitlementController.GetEntitlementsのHTTPハンドラーテスト(#985 CodeRabbit指摘)。
//
// 組織IDが解決できない、または組織取得に失敗した場合、entitlement.CurrentPlan()
// (DEFAULT_PLAN未設定時はPlanPro)へフォールバックしていると、一時的な障害で
// Free/期限切れ組織にもPro機能を返してしまう。fail-closed(PlanFree)であることを確認する。

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	usercontrollers "Backend/internal/controllers/user"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/services/organization"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func withOrganizationID(r *http.Request, orgID uint) *http.Request {
	ctx := context.WithValue(r.Context(), middleware.OrganizationIDContextKey, orgID)
	return r.WithContext(ctx)
}

func TestEntitlementController_GetEntitlements_NoOrgContext_FailsClosed(t *testing.T) {
	c := usercontrollers.NewEntitlementController(nil)
	req := httptest.NewRequest(http.MethodGet, "/api/entitlements", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, c.GetEntitlements, testsupport.NewCtx(req, rec), http.StatusOK)

	var body map[string]any
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "free", body["plan"])
}

func TestEntitlementController_GetEntitlements_OrgLookupError_FailsClosed(t *testing.T) {
	repo := &mocks.OrganizationRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(nil, errors.New("db error"))
	c := usercontrollers.NewEntitlementController(organization.NewOrganizationService(repo))

	req := withOrganizationID(httptest.NewRequest(http.MethodGet, "/api/entitlements", nil), 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, c.GetEntitlements, testsupport.NewCtx(req, rec), http.StatusOK)

	var body map[string]any
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "free", body["plan"])
	features := body["features"].(map[string]any)
	assert.Equal(t, false, features["export"])
}

func TestEntitlementController_GetEntitlements_OrgResolved_UsesOrgPlan(t *testing.T) {
	repo := &mocks.OrganizationRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(&models.Organization{ID: 1, Plan: "pro"}, nil)
	c := usercontrollers.NewEntitlementController(organization.NewOrganizationService(repo))

	req := withOrganizationID(httptest.NewRequest(http.MethodGet, "/api/entitlements", nil), 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, c.GetEntitlements, testsupport.NewCtx(req, rec), http.StatusOK)

	var body map[string]any
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "pro", body["plan"])
}

// SOCAIAGENT-989: 学校の契約があれば学校を優先し、学校が使えなければ学園の契約。
func TestEntitlementController_GetEntitlements_SchoolContract(t *testing.T) {
	str := func(s string) *string { return &s }
	past := time.Now().Add(-24 * time.Hour)
	cases := []struct {
		name      string
		orgPlan   string
		school    *models.School
		schoolErr error
		want      string
	}{
		{"学園は未契約・学校が standard", "free", &models.School{OrganizationID: 1, Plan: str("standard")}, nil, "standard"},
		{"学園は未契約・学校が決まらない学生は free", "free", nil, nil, "free"},
		{"学園が pro・学校の契約が空 → 継承", "pro", &models.School{OrganizationID: 1}, nil, "pro"},
		{"学校の契約が期限切れ → 学園の契約", "standard", &models.School{OrganizationID: 1, Plan: str("pro"), ContractEndDate: &past}, nil, "standard"},
		{"学校の契約が期限切れで学園も未契約 → free", "free", &models.School{OrganizationID: 1, Plan: str("pro"), ContractEndDate: &past}, nil, "free"},
		{"学校を取れなければ fail-closed で free（学園が pro でも）", "pro", nil, errors.New("db error"), "free"},
		{"別の学園の学校は使わない", "free", &models.School{OrganizationID: 2, Plan: str("pro")}, nil, "free"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &mocks.OrganizationRepositoryMock{}
			repo.On("FindByID", uint(1)).Return(&models.Organization{ID: 1, Plan: tc.orgPlan}, nil)
			repo.On("FindUserSchool", mock.Anything, uint(5)).Return(tc.school, tc.schoolErr)
			c := usercontrollers.NewEntitlementController(organization.NewOrganizationService(repo))

			req := withOrganizationID(httptest.NewRequest(http.MethodGet, "/api/entitlements", nil), 1)
			req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDContextKey, uint(5)))
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, c.GetEntitlements, testsupport.NewCtx(req, rec), http.StatusOK)

			var body map[string]any
			assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Equal(t, tc.want, body["plan"])
		})
	}
}

type fakeAdminSchools struct {
	schools []models.School
	err     error
}

func (f fakeAdminSchools) ListAdminSchools(uint) ([]models.School, error) { return f.schools, f.err }

// SOCAIAGENT-989: 担当校のある先生・職員は、管理 API と同じ担当校の最高プランで画面の機能を出し分ける。
func TestEntitlementController_GetEntitlements_AdminUsesAssignedSchoolsPlan(t *testing.T) {
	std, pro := "standard", "pro"
	cases := []struct {
		name  string
		admin fakeAdminSchools
		want  string
	}{
		{"学園は未契約・担当校の1つが standard", fakeAdminSchools{schools: []models.School{{ID: 1, OrganizationID: 1}, {ID: 2, OrganizationID: 1, Plan: &std}}}, "standard"},
		{"担当校のうち最も高い", fakeAdminSchools{schools: []models.School{{ID: 1, OrganizationID: 1, Plan: &std}, {ID: 2, OrganizationID: 1, Plan: &pro}}}, "pro"},
		{"担当校が無ければ利用者自身の判定のまま（free）", fakeAdminSchools{}, "free"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &mocks.OrganizationRepositoryMock{}
			repo.On("FindByID", uint(1)).Return(&models.Organization{ID: 1, Plan: "free"}, nil)
			repo.On("FindUserSchool", mock.Anything, uint(5)).Return(nil, nil)
			c := usercontrollers.NewEntitlementController(organization.NewOrganizationService(repo))
			c.SetSchoolService(tc.admin)

			req := withOrganizationID(httptest.NewRequest(http.MethodGet, "/api/entitlements", nil), 1)
			req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDContextKey, uint(5)))
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, c.GetEntitlements, testsupport.NewCtx(req, rec), http.StatusOK)

			var body map[string]any
			assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Equal(t, tc.want, body["plan"])
		})
	}
}

// 担当校を取れないときは、学園が pro でも画面には free を返す（管理 API の fail-closed と判定をそろえる）。
func TestEntitlementController_GetEntitlements_AdminSchoolsError_FailsClosed(t *testing.T) {
	repo := &mocks.OrganizationRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(&models.Organization{ID: 1, Plan: "pro"}, nil)
	repo.On("FindUserSchool", mock.Anything, uint(5)).Return(nil, nil)
	c := usercontrollers.NewEntitlementController(organization.NewOrganizationService(repo))
	c.SetSchoolService(fakeAdminSchools{err: errors.New("db")})

	req := withOrganizationID(httptest.NewRequest(http.MethodGet, "/api/entitlements", nil), 1)
	req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDContextKey, uint(5)))
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, c.GetEntitlements, testsupport.NewCtx(req, rec), http.StatusOK)

	var body map[string]any
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "free", body["plan"])
}

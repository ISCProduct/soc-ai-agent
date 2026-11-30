package admin_test

// AdminCostsControllerのHTTPハンドラーテスト (Issue #430)
//
// 実行: cd Backend && go test ./internal/controllers/admin/... -run "AdminCosts" -v

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/services/costs"
	ifaces "Backend/internal/services/interfaces"
	interviewsvc "Backend/internal/services/interview"

	"github.com/stretchr/testify/mock"
)

func newAdminCostsController(cost ifaces.APICostService, realtime ifaces.RealtimeUsageService) *admincontrollers.AdminCostsController {
	return admincontrollers.NewAdminCostsController(cost, realtime)
}

// ===== Summary =====

func TestAdminCostsController_Summary_CostServiceError(t *testing.T) {
	cost := &mocks.APICostServiceMock{}
	cost.On("GetCurrentMonthTotal").Return(0.0, errors.New("db error"))

	req := httptest.NewRequest(http.MethodGet, "/api/admin/costs/summary", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCostsController(cost, nil).Summary, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	cost.AssertExpectations(t)
}

func TestAdminCostsController_Summary_ModelBreakdownError(t *testing.T) {
	cost := &mocks.APICostServiceMock{}
	cost.On("GetCurrentMonthTotal").Return(1.5, nil)
	cost.On("GetModelBreakdown", mock.Anything).Return(nil, errors.New("breakdown error"))

	req := httptest.NewRequest(http.MethodGet, "/api/admin/costs/summary", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCostsController(cost, nil).Summary, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	cost.AssertExpectations(t)
}

func TestAdminCostsController_Summary_Success_NoRealtime(t *testing.T) {
	cost := &mocks.APICostServiceMock{}
	cost.On("GetCurrentMonthTotal").Return(1.5, nil)
	cost.On("GetModelBreakdown", mock.Anything).Return([]costs.ModelCostSummary{}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/costs/summary", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCostsController(cost, nil).Summary, testsupport.NewCtx(req, rec), http.StatusOK)
	cost.AssertExpectations(t)
}

func TestAdminCostsController_Summary_Success_WithRealtime(t *testing.T) {
	cost := &mocks.APICostServiceMock{}
	realtime := &mocks.RealtimeUsageServiceMock{}
	cost.On("GetCurrentMonthTotal").Return(1.5, nil)
	cost.On("GetModelBreakdown", mock.Anything).Return([]costs.ModelCostSummary{}, nil)
	realtime.On("CurrentMonthTotalCost").Return(0.5, nil)
	realtime.On("CurrentActiveCount").Return(int64(3), nil)
	realtime.On("GetUserBreakdown", 30, 20).Return([]costs.RealtimeUserSummary{}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/costs/summary", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCostsController(cost, realtime).Summary, testsupport.NewCtx(req, rec), http.StatusOK)
	cost.AssertExpectations(t)
	realtime.AssertExpectations(t)
}

func TestAdminCostsController_Summary_IncludesCompanySearch(t *testing.T) {
	cost := &mocks.APICostServiceMock{}
	budget := &mocks.CompanySearchBudgetServiceMock{}
	cost.On("GetCurrentMonthTotal").Return(1.5, nil)
	cost.On("GetModelBreakdown", mock.Anything).Return([]costs.ModelCostSummary{}, nil)
	budget.On("Status").Return(costs.CompanySearchBudgetStatus{
		Month: "2026-07", Count: 12, Limit: 2000, Remaining: 1988, Enforce: true, Exceeded: false,
	}, nil)

	ctrl := admincontrollers.NewAdminCostsController(cost, nil, budget)
	req := httptest.NewRequest(http.MethodGet, "/api/admin/costs/summary", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, ctrl.Summary, testsupport.NewCtx(req, rec), http.StatusOK)

	body := rec.Body.String()
	if !strings.Contains(body, `"company_search"`) {
		t.Fatalf("response missing company_search: %s", body)
	}
	if !strings.Contains(body, `"remaining":1988`) {
		t.Fatalf("response missing remaining: %s", body)
	}
	budget.AssertExpectations(t)
	cost.AssertExpectations(t)
}

// ===== Daily =====

func TestAdminCostsController_Daily_ServiceError(t *testing.T) {
	cost := &mocks.APICostServiceMock{}
	cost.On("GetDailyCosts", 30).Return(nil, errors.New("db error"))

	req := httptest.NewRequest(http.MethodGet, "/api/admin/costs/daily", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCostsController(cost, nil).Daily, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	cost.AssertExpectations(t)
}

func TestAdminCostsController_Daily_Success_NoRealtime(t *testing.T) {
	cost := &mocks.APICostServiceMock{}
	cost.On("GetDailyCosts", 30).Return([]costs.DailyCostSummary{}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/costs/daily", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCostsController(cost, nil).Daily, testsupport.NewCtx(req, rec), http.StatusOK)
	cost.AssertExpectations(t)
}

func TestAdminCostsController_Daily_Success_WithRealtime(t *testing.T) {
	cost := &mocks.APICostServiceMock{}
	realtime := &mocks.RealtimeUsageServiceMock{}
	cost.On("GetDailyCosts", 30).Return([]costs.DailyCostSummary{}, nil)
	realtime.On("GetDailyUsage", 30).Return([]costs.RealtimeDailySummary{}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/costs/daily", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCostsController(cost, realtime).Daily, testsupport.NewCtx(req, rec), http.StatusOK)
}

// ===== Monthly =====

func TestAdminCostsController_Monthly_ServiceError(t *testing.T) {
	cost := &mocks.APICostServiceMock{}
	cost.On("GetMonthlyCosts", 12).Return(nil, errors.New("db error"))

	req := httptest.NewRequest(http.MethodGet, "/api/admin/costs/monthly", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCostsController(cost, nil).Monthly, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	cost.AssertExpectations(t)
}

func TestAdminCostsController_Monthly_Success_NoRealtime(t *testing.T) {
	cost := &mocks.APICostServiceMock{}
	cost.On("GetMonthlyCosts", 12).Return([]costs.MonthlyCostSummary{}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/costs/monthly", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCostsController(cost, nil).Monthly, testsupport.NewCtx(req, rec), http.StatusOK)
	cost.AssertExpectations(t)
}

func TestAdminCostsController_Monthly_Success_WithRealtime(t *testing.T) {
	cost := &mocks.APICostServiceMock{}
	realtime := &mocks.RealtimeUsageServiceMock{}
	cost.On("GetMonthlyCosts", 12).Return([]costs.MonthlyCostSummary{}, nil)
	realtime.On("GetMonthlyUsage", 12).Return([]costs.RealtimeMonthlySummary{}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/costs/monthly", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCostsController(cost, realtime).Monthly, testsupport.NewCtx(req, rec), http.StatusOK)

}

type capacityStub struct{}

func (capacityStub) Active(context.Context) (int64, error) { return 5, nil }
func (capacityStub) Limit() int64                          { return 30 }
func (capacityStub) OrgLimit() int64                       { return 10 }
func (capacityStub) ActiveByOrg(context.Context, int) ([]interviewsvc.OrgActive, error) {
	return []interviewsvc.OrgActive{{OrganizationID: 2, Active: 3}, {OrganizationID: 9, Active: 2}}, nil
}

type orgNamesStub struct{}

func (orgNamesStub) NamesByIDs(context.Context, []uint) (map[uint]string, error) {
	return map[uint]string{2: "テスト学園"}, nil
}

// interview_capacity に学校別の現在数（組織ID+組織名）と学校上限が入る (SOCAIAGENT-823)。
func TestAdminCostsController_Summary_InterviewCapacityByOrg(t *testing.T) {
	cost := &mocks.APICostServiceMock{}
	cost.On("GetCurrentMonthTotal").Return(1.5, nil)
	cost.On("GetModelBreakdown", mock.Anything).Return([]costs.ModelCostSummary{}, nil)
	ctrl := newAdminCostsController(cost, nil)
	ctrl.SetInterviewCapacity(capacityStub{})
	ctrl.SetOrganizationNames(orgNamesStub{})

	req := httptest.NewRequest(http.MethodGet, "/api/admin/costs/summary", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, ctrl.Summary, testsupport.NewCtx(req, rec), http.StatusOK)

	var body struct {
		IC struct {
			Active   int64 `json:"active"`
			Limit    int64 `json:"limit"`
			OrgLimit int64 `json:"org_limit"`
			Orgs     []struct {
				ID     uint   `json:"organization_id"`
				Name   string `json:"organization_name"`
				Active int64  `json:"active"`
			} `json:"orgs"`
		} `json:"interview_capacity"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	ic := body.IC
	if ic.Active != 5 || ic.Limit != 30 || ic.OrgLimit != 10 || len(ic.Orgs) != 2 {
		t.Fatalf("interview_capacity=%+v", ic)
	}
	if ic.Orgs[0].ID != 2 || ic.Orgs[0].Name != "テスト学園" || ic.Orgs[0].Active != 3 || ic.Orgs[1].Name != "" {
		t.Fatalf("orgs=%+v", ic.Orgs)
	}
}

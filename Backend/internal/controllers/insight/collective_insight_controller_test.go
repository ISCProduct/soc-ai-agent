package insight_test

// CollectiveInsightControllerのHTTPハンドラーテスト
//
// 実行: cd Backend && go test ./internal/controllers/insight/... -run CollectiveInsight -v

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"Backend/internal/controllers/httpapi"
	insightcontrollers "Backend/internal/controllers/insight"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/services/flywheel"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newCollectiveInsightController(svc *mocks.CollectiveInsightServiceMock) *insightcontrollers.CollectiveInsightController {
	return insightcontrollers.NewCollectiveInsightController(svc)
}

// ---- GetRecommendations ----

func TestCollectiveInsightController_GetRecommendations_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/collective-insights/recommendations", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, insightcontrollers.NewCollectiveInsightController(nil).GetRecommendations, testsupport.NewCtx(req, rec), http.StatusUnauthorized)
}

func TestCollectiveInsightController_GetRecommendations_MissingSessionID(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/collective-insights/recommendations", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, insightcontrollers.NewCollectiveInsightController(nil).GetRecommendations, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestCollectiveInsightController_GetRecommendations_ServiceError(t *testing.T) {
	svc := &mocks.CollectiveInsightServiceMock{}
	svc.On("GetCollectiveRecommendations", uint(1), "sess-1", []uint(nil)).
		Return(nil, errors.New("DB error"))

	req := httptest.NewRequest(http.MethodGet, "/api/collective-insights/recommendations?session_id=sess-1", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCollectiveInsightController(svc).GetRecommendations, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	svc.AssertExpectations(t)
}

func TestCollectiveInsightController_GetRecommendations_Success(t *testing.T) {
	svc := &mocks.CollectiveInsightServiceMock{}
	items := []flywheel.CollectiveRecommendItem{
		{CompanyID: 10, CompanyName: "テスト株式会社", PassCount: 8, SimilarUsers: 10},
	}
	svc.On("GetCollectiveRecommendations", uint(1), "sess-abc", []uint(nil)).Return(items, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/collective-insights/recommendations?session_id=sess-abc", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCollectiveInsightController(svc).GetRecommendations, testsupport.NewCtx(req, rec), http.StatusOK)

	var resp map[string]any
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	assert.Equal(t, float64(1), resp["count"])
	svc.AssertExpectations(t)
}

// SOCAIAGENT-780: 空の結果は null ではなく [] で返す
func TestCollectiveInsightController_GetRecommendations_NilFromService_ReturnsEmptyArray(t *testing.T) {
	svc := &mocks.CollectiveInsightServiceMock{}
	svc.On("GetCollectiveRecommendations", uint(1), "sess-1", []uint(nil)).Return(nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/collective-insights/recommendations?session_id=sess-1", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCollectiveInsightController(svc).GetRecommendations, testsupport.NewCtx(req, rec), http.StatusOK)

	var resp map[string]json.RawMessage
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	assert.JSONEq(t, `[]`, string(resp["recommendations"]))
	assert.JSONEq(t, `0`, string(resp["count"]))
	svc.AssertExpectations(t)
}

// ---- GetTopPassRateCompanies ----

// SOCAIAGENT-780: サービスが nil を返しても、companies は null ではなく []
func TestCollectiveInsightController_GetTopPassRateCompanies_NilFromService_ReturnsEmptyArray(t *testing.T) {
	svc := &mocks.CollectiveInsightServiceMock{}
	svc.On("GetTopPassRateCompanies", 10).Return(nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/collective-insights/top-companies", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCollectiveInsightController(svc).GetTopPassRateCompanies, testsupport.NewCtx(req, rec), http.StatusOK)

	var resp map[string]json.RawMessage
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	assert.JSONEq(t, `[]`, string(resp["companies"]))
	svc.AssertExpectations(t)
}

func TestCollectiveInsightController_GetTopPassRateCompanies_ServiceError(t *testing.T) {
	svc := &mocks.CollectiveInsightServiceMock{}
	svc.On("GetTopPassRateCompanies", 10).Return(nil, errors.New("DB error"))

	req := httptest.NewRequest(http.MethodGet, "/api/collective-insights/top-companies", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCollectiveInsightController(svc).GetTopPassRateCompanies, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	svc.AssertExpectations(t)
}

func TestCollectiveInsightController_GetTopPassRateCompanies_Success(t *testing.T) {
	svc := &mocks.CollectiveInsightServiceMock{}
	svc.On("GetTopPassRateCompanies", 10).Return(nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/collective-insights/top-companies", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCollectiveInsightController(svc).GetTopPassRateCompanies, testsupport.NewCtx(req, rec), http.StatusOK)
	svc.AssertExpectations(t)
}

// TestCollectiveInsightController_GetTopPassRateCompanies_LimitClamped は limit が上限で頭打ちになることを検証する（SOCAIAGENT-739）。
func TestCollectiveInsightController_GetTopPassRateCompanies_LimitClamped(t *testing.T) {
	tests := []struct {
		name      string
		query     string
		wantLimit int
	}{
		{name: "巨大な limit は上限", query: "?limit=1000000", wantLimit: httpapi.MaxListLimit},
		{name: "上限内はそのまま", query: "?limit=5", wantLimit: 5},
		{name: "不正値は既定の10件", query: "?limit=-3", wantLimit: 10},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &mocks.CollectiveInsightServiceMock{}
			svc.On("GetTopPassRateCompanies", tt.wantLimit).Return(nil, nil)
			req := httptest.NewRequest(http.MethodGet, "/api/collective-insights/top-companies"+tt.query, nil)
			testsupport.AssertStatus(t, newCollectiveInsightController(svc).GetTopPassRateCompanies, testsupport.NewCtx(req, httptest.NewRecorder()), http.StatusOK)
			svc.AssertExpectations(t)
		})
	}
}

// ---- UpdateConsent ----

func TestCollectiveInsightController_UpdateConsent_Unauthorized(t *testing.T) {
	body, _ := json.Marshal(map[string]bool{"allow": true})
	req := httptest.NewRequest(http.MethodPut, "/api/collective-insights/consent", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, insightcontrollers.NewCollectiveInsightController(nil).UpdateConsent, testsupport.NewCtx(req, rec), http.StatusUnauthorized)
}

func TestCollectiveInsightController_UpdateConsent_InvalidBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPut, "/api/collective-insights/consent", bytes.NewBufferString("not-json"))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, insightcontrollers.NewCollectiveInsightController(nil).UpdateConsent, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestCollectiveInsightController_UpdateConsent_Success(t *testing.T) {
	svc := &mocks.CollectiveInsightServiceMock{}
	svc.On("UpdateConsent", uint(1), true).Return(nil)

	body, _ := json.Marshal(map[string]bool{"allow": true})
	req := httptest.NewRequest(http.MethodPut, "/api/collective-insights/consent", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCollectiveInsightController(svc).UpdateConsent, testsupport.NewCtx(req, rec), http.StatusOK)

	var resp map[string]any
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	assert.Equal(t, true, resp["allow"])
	svc.AssertExpectations(t)
}

// ---- RecordAction ----

func TestCollectiveInsightController_RecordAction_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/collective-insights/actions", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, insightcontrollers.NewCollectiveInsightController(nil).RecordAction, testsupport.NewCtx(req, rec), http.StatusUnauthorized)
}

func TestCollectiveInsightController_RecordAction_InvalidBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/collective-insights/actions", bytes.NewBufferString("not-json"))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, insightcontrollers.NewCollectiveInsightController(nil).RecordAction, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestCollectiveInsightController_RecordAction_MissingFields(t *testing.T) {
	tests := []struct {
		name string
		body map[string]any
	}{
		{"company_id=0", map[string]any{"company_id": 0, "action_type": "viewed"}},
		{"action_type empty", map[string]any{"company_id": 1, "action_type": ""}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			body, _ := json.Marshal(tc.body)
			req := httptest.NewRequest(http.MethodPost, "/api/collective-insights/actions", bytes.NewBuffer(body))
			req.Header.Set("Content-Type", "application/json")
			req = testsupport.WithUserID(req, 1)
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, insightcontrollers.NewCollectiveInsightController(nil).RecordAction, testsupport.NewCtx(req, rec), http.StatusBadRequest)
		})
	}
}

func TestCollectiveInsightController_RecordAction_InvalidActionType(t *testing.T) {
	// applied / passed / rejected は応募サービスの状態遷移からだけ記録する。学生の自己申告は受け付けない。
	for _, at := range []string{"unknown", "liked", "clicked", "applied", "passed", "rejected"} {
		t.Run(at, func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{"company_id": 1, "action_type": at})
			req := httptest.NewRequest(http.MethodPost, "/api/collective-insights/actions", bytes.NewBuffer(body))
			req.Header.Set("Content-Type", "application/json")
			req = testsupport.WithUserID(req, 1)
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, insightcontrollers.NewCollectiveInsightController(nil).RecordAction, testsupport.NewCtx(req, rec), http.StatusBadRequest)
		})
	}
}

func TestCollectiveInsightController_RecordAction_Success(t *testing.T) {
	svc := &mocks.CollectiveInsightServiceMock{}
	svc.On("RecordAction", uint(1), "sess-1", uint(10), "viewed").Return(nil)

	body, _ := json.Marshal(map[string]any{"session_id": "sess-1", "company_id": 10, "action_type": "viewed"})
	req := httptest.NewRequest(http.MethodPost, "/api/collective-insights/actions", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCollectiveInsightController(svc).RecordAction, testsupport.NewCtx(req, rec), http.StatusCreated)
	svc.AssertExpectations(t)
}

// ---- RebuildSummaries ----

func TestCollectiveInsightController_RebuildSummaries_ServiceError(t *testing.T) {
	svc := &mocks.CollectiveInsightServiceMock{}
	svc.On("RebuildSummaries").Return(errors.New("rebuild failed"))

	req := httptest.NewRequest(http.MethodPost, "/api/admin/collective-insights/rebuild-summaries", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCollectiveInsightController(svc).RebuildSummaries, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	svc.AssertExpectations(t)
}

func TestCollectiveInsightController_RebuildSummaries_Success(t *testing.T) {
	svc := &mocks.CollectiveInsightServiceMock{}
	svc.On("RebuildSummaries").Return(nil)

	req := httptest.NewRequest(http.MethodPost, "/api/admin/collective-insights/rebuild-summaries", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCollectiveInsightController(svc).RebuildSummaries, testsupport.NewCtx(req, rec), http.StatusOK)
	svc.AssertExpectations(t)
}

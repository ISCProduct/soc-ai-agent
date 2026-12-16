package admin_test

import (
	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/openai"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// capitalRatioRecorder は UpsertCapitalRelation に渡された比率を関係種別ごとに記録する。
// protectedChild に入れた子は、出典のある行に守られて書かなかったものとして false を返す。
type capitalRatioRecorder struct {
	ratios         map[string]*float64
	protectedChild map[uint]bool
}

func (r *capitalRatioRecorder) UpsertBusinessRelation(uint, uint, string, string) error { return nil }
func (r *capitalRatioRecorder) UpsertCapitalRelation(_, childID uint, relationType string, ratio *float64, _ string) (bool, error) {
	if r.protectedChild[childID] {
		return false, nil
	}
	r.ratios[relationType] = ratio
	return true, nil
}
func (r *capitalRatioRecorder) GetRelationsByCompanyID(uint) ([]models.CompanyRelation, error) {
	return nil, nil
}
func (r *capitalRatioRecorder) GetRelationsByCompanyIDs([]uint) ([]models.CompanyRelation, error) {
	return nil, nil
}
func (r *capitalRatioRecorder) GetMarketInfoByCompanyID(uint) (*models.CompanyMarketInfo, error) {
	return nil, nil
}
func (r *capitalRatioRecorder) GetMarketInfoByCompanyIDs([]uint) (map[uint]*models.CompanyMarketInfo, error) {
	return nil, nil
}
func (r *capitalRatioRecorder) UpsertMarketInfo(*models.CompanyMarketInfo) error { return nil }

// SOCAIAGENT-1000: AI が名前だけ返した子会社・関連会社に、比率を補わず空（nil）のまま保存する。
func TestAdminCompanyGraphController_EnrichRelations_KeepsUnknownRatioNil(t *testing.T) {
	aiJSON := `{"subsidiaries":["子会社A"],"affiliates":["関連会社B"],"business_partners":[]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": aiJSON}}},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 20},
		})
	}))
	defer server.Close()

	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(&models.Company{ID: 1, Name: "テスト株式会社"}, nil)
	repo.On("FindByName", "子会社A").Return(&models.Company{ID: 2, Name: "子会社A"}, nil)
	repo.On("FindByName", "関連会社B").Return(&models.Company{ID: 3, Name: "関連会社B"}, nil)
	repo.On("Create", mock.Anything).Return(nil)
	relRepo := &capitalRatioRecorder{ratios: map[string]*float64{}}

	c := admincontrollers.NewAdminCompanyGraphController(nil, repo, relRepo, nil, openai.NewWithBaseURL(server.URL, "gpt-4o-mini"))
	req := httptest.NewRequest(http.MethodPost, "/api/admin/company-graph/enrich-relations", strings.NewReader(`{"company_id":1}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	require.NoError(t, c.EnrichRelations(testsupport.NewCtx(req, rec)))
	require.Equal(t, http.StatusOK, rec.Code)

	for _, relationType := range []string{"capital_subsidiary", "capital_affiliate"} {
		ratio, saved := relRepo.ratios[relationType]
		require.True(t, saved, "%s が保存されていない", relationType)
		assert.Nil(t, ratio, "%s の比率は空のまま保存する", relationType)
	}
}

// 守られて書かなかった資本関係は saved と監査ログの件数に数えない（SOCAIAGENT-1001）。
func TestAdminCompanyGraphController_EnrichRelations_CountsOnlyWritten(t *testing.T) {
	aiJSON := `{"subsidiaries":["子会社A","子会社C"],"affiliates":[],"business_partners":[]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": aiJSON}}},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 20},
		})
	}))
	defer server.Close()

	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(&models.Company{ID: 1, Name: "テスト株式会社"}, nil)
	repo.On("FindByName", "子会社A").Return(&models.Company{ID: 2, Name: "子会社A"}, nil)
	repo.On("FindByName", "子会社C").Return(&models.Company{ID: 4, Name: "子会社C"}, nil)
	relRepo := &capitalRatioRecorder{ratios: map[string]*float64{}, protectedChild: map[uint]bool{4: true}}
	audit := &auditCountRecorder{}

	c := admincontrollers.NewAdminCompanyGraphController(nil, repo, relRepo, audit, openai.NewWithBaseURL(server.URL, "gpt-4o-mini"))
	req := httptest.NewRequest(http.MethodPost, "/api/admin/company-graph/enrich-relations", strings.NewReader(`{"company_id":1}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Admin-Email", "admin@example.com")
	rec := httptest.NewRecorder()
	require.NoError(t, c.EnrichRelations(testsupport.NewCtx(req, rec)))
	require.Equal(t, http.StatusOK, rec.Code)

	var body struct {
		Saved int `json:"saved"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, 1, body.Saved)
	assert.Equal(t, 1, audit.saved)
}

// auditCountRecorder は監査ログに記録された saved を覚える。
type auditCountRecorder struct{ saved int }

func (a *auditCountRecorder) Record(_ string, _ string, _ string, _ uint, detail map[string]any) {
	if v, ok := detail["saved"].(int); ok {
		a.saved = v
	}
}
func (a *auditCountRecorder) List(int) ([]models.AuditLog, error) { return nil, nil }

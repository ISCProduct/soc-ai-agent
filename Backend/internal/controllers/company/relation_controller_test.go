package company_test

// CompanyRelationControllerのHTTPハンドラーテスト (Issue #432)
//
// 実行: cd Backend && go test ./internal/controllers/company/... -run CompanyRelation -v

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"

	"Backend/internal/companyfetch"
	companycontrollers "Backend/internal/controllers/company"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/openai"
	companysvc "Backend/internal/services/company"
	"Backend/internal/usagectx"

	"gorm.io/gorm"
)

func newCompanyRelationController(repo *mocks.CompanyRelationQueryRepositoryMock) *companycontrollers.CompanyRelationController {
	return companycontrollers.NewCompanyRelationController(repo, nil)
}

// ---- GetCompanyRelations ----

func TestCompanyRelationController_GetCompanyRelations_Success(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	relations := []models.CompanyRelation{{RelationType: "capital_subsidiary"}}
	repo.On("GetByCompanyID", uint(1)).Return(relations, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/companies/1/relations", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCompanyRelations, ctx, http.StatusOK)
	repo.AssertExpectations(t)
}

func TestCompanyRelationController_GetCompanyRelations_ServiceError(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetByCompanyID", uint(1)).Return(nil, errors.New("db error"))

	req := httptest.NewRequest(http.MethodGet, "/api/companies/1/relations", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCompanyRelations, ctx, http.StatusInternalServerError)
	repo.AssertExpectations(t)
}

// ---- GetCompanyMarketInfo ----

func TestCompanyRelationController_GetCompanyMarketInfo_Success(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	info := &models.CompanyMarketInfo{CompanyID: 1}
	repo.On("GetMarketInfoByCompanyID", uint(1)).Return(info, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/companies/1/market-info", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCompanyMarketInfo, ctx, http.StatusOK)
	repo.AssertExpectations(t)
}

func TestCompanyRelationController_GetCompanyMarketInfo_NotFound(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetMarketInfoByCompanyID", uint(1)).Return(nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/companies/1/market-info", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCompanyMarketInfo, ctx, http.StatusNotFound)
	repo.AssertExpectations(t)
}

func TestCompanyRelationController_GetCompanyMarketInfo_ServiceError(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetMarketInfoByCompanyID", uint(1)).Return(nil, errors.New("db error"))

	req := httptest.NewRequest(http.MethodGet, "/api/companies/1/market-info", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCompanyMarketInfo, ctx, http.StatusInternalServerError)
	repo.AssertExpectations(t)
}

// ---- GetAllCompanyRelations ----

func TestCompanyRelationController_GetAllCompanyRelations_Success(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetAll").Return([]models.CompanyRelation{}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/companies/relations/all", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetAllCompanyRelations, testsupport.NewCtx(req, rec), http.StatusOK)
	repo.AssertExpectations(t)
}

func TestCompanyRelationController_GetAllCompanyRelations_ServiceError(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetAll").Return(nil, errors.New("db error"))

	req := httptest.NewRequest(http.MethodGet, "/api/companies/relations/all", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetAllCompanyRelations, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	repo.AssertExpectations(t)
}

// 出典の無い比率（AI 推定・旧データ）は、関係の API の JSON に出さない。出典つきの比率（EDINET・確認済み CSV・
// 未確認の IR・取り込み・シード）は今までどおり返す（SOCAIAGENT-1001）。/relations と /:id/relations の両方。
func TestCompanyRelationController_Relations_HideUnsourcedRatio(t *testing.T) {
	ratio := func(v float64) *float64 { return &v }
	rows := func() []models.CompanyRelation {
		return []models.CompanyRelation{
			{ID: 1, RelationType: "capital_subsidiary", Ratio: ratio(100), SourceType: "legacy", VerificationStatus: "legacy"},
			{ID: 2, RelationType: "capital_subsidiary", Ratio: ratio(51), SourceType: "edinet", VerificationStatus: "verified"},
			{ID: 3, RelationType: "capital_affiliate", Ratio: ratio(30), SourceType: "press_release", SourceURL: "https://example.com/ir", VerificationStatus: "candidate"},
			{ID: 4, RelationType: "capital_subsidiary", Ratio: ratio(45), SourceType: "legacy", VerificationStatus: "legacy", Description: "記載" + models.FactRelationDescSuffix},
			{ID: 5, RelationType: "capital_subsidiary", Ratio: ratio(60), SourceType: "official_document", VerificationStatus: "verified", DataImportID: "imp-1"},
		}
	}
	want := map[float64]any{1: nil, 2: 51.0, 3: 30.0, 4: 45.0, 5: 60.0}
	tests := []struct {
		name  string
		setup func(repo *mocks.CompanyRelationQueryRepositoryMock)
		call  func(ctrl *companycontrollers.CompanyRelationController, ctx echo.Context) error
		param string
	}{
		{"全件", func(repo *mocks.CompanyRelationQueryRepositoryMock) { repo.On("GetAll").Return(rows(), nil) },
			(*companycontrollers.CompanyRelationController).GetAllCompanyRelations, ""},
		{"企業ごと", func(repo *mocks.CompanyRelationQueryRepositoryMock) {
			repo.On("GetByCompanyID", uint(9)).Return(rows(), nil)
		},
			(*companycontrollers.CompanyRelationController).GetCompanyRelations, "9"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mocks.CompanyRelationQueryRepositoryMock{}
			tt.setup(repo)
			rec := httptest.NewRecorder()
			ctx := testsupport.NewCtx(httptest.NewRequest(http.MethodGet, "/api/companies/relations", nil), rec)
			if tt.param != "" {
				ctx.SetParamNames("id")
				ctx.SetParamValues(tt.param)
			}
			if err := tt.call(newCompanyRelationController(repo), ctx); err != nil {
				t.Fatal(err)
			}
			var body []map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			for _, r := range body {
				id := r["id"].(float64)
				got, has := r["ratio"]
				if w := want[id]; w == nil {
					if has {
						t.Errorf("id=%v: 出典の無い比率を返した: %v", id, got)
					}
				} else if got != w {
					t.Errorf("id=%v: ratio = %v, want %v", id, got, w)
				}
			}
		})
	}
}

// ---- GetAllMarketInfo ----

func TestCompanyRelationController_GetAllMarketInfo_Success(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetAllMarketInfo").Return([]models.CompanyMarketInfo{}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/companies/market-info/all", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetAllMarketInfo, testsupport.NewCtx(req, rec), http.StatusOK)
	repo.AssertExpectations(t)
}

// ---- GetCompanyByID ----

func TestCompanyRelationController_GetCompanyByID_NotFound(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetCompanyByID", uint(1)).Return(nil, gorm.ErrRecordNotFound)

	req := httptest.NewRequest(http.MethodGet, "/api/companies/1", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCompanyByID, ctx, http.StatusNotFound)
	repo.AssertExpectations(t)
}

func TestCompanyRelationController_GetCompanyByID_Success(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	company := &models.Company{Name: "Test Corp"}
	repo.On("GetCompanyByID", uint(1)).Return(company, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/companies/1", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCompanyByID, ctx, http.StatusOK)
	repo.AssertExpectations(t)
}

// ---- GetCompanyJobPositions ----

func TestCompanyRelationController_GetCompanyJobPositions_Success(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	positions := []models.CompanyJobPosition{{CompanyID: 1, Title: "Engineer"}}
	repo.On("GetJobPositionsByCompany", uint(1)).Return(positions, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/companies/1/job-positions", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCompanyJobPositions, ctx, http.StatusOK)
	repo.AssertExpectations(t)
}

// ---- GetCompanies ----

func TestCompanyRelationController_GetCompanies_Success(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	companies := []models.Company{{Name: "Test Corp"}}
	repo.On("GetCompaniesFiltered", 10, 0, "", "", "").Return(companies, int64(1), nil)

	req := httptest.NewRequest(http.MethodGet, "/api/companies", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCompanies, testsupport.NewCtx(req, rec), http.StatusOK)
	repo.AssertExpectations(t)
}

func TestCompanyRelationController_GetCompanies_ServiceError(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetCompaniesFiltered", 10, 0, "", "", "").Return(nil, int64(0), errors.New("db error"))

	req := httptest.NewRequest(http.MethodGet, "/api/companies", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCompanies, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	repo.AssertExpectations(t)
}

type denyRelationSearchBudget struct{}

func (denyRelationSearchBudget) AllowSearch() error {
	return companyfetch.ErrSearchBudgetExceeded
}

func newValidatedRelationController(client *openai.Client, budget companyfetch.SearchBudget) *companycontrollers.CompanyRelationController {
	svc := companysvc.NewCompanyValidationService(nil, client)
	if budget != nil {
		svc.SetSearchBudget(budget)
	}
	ctrl := newCompanyRelationController(&mocks.CompanyRelationQueryRepositoryMock{})
	ctrl.SetCompanyValidator(svc)
	return ctrl
}

func TestCompanyRelationController_WebSearchCompanies_EmptyQuery(t *testing.T) {
	ctrl := newCompanyRelationController(&mocks.CompanyRelationQueryRepositoryMock{})
	req := httptest.NewRequest(http.MethodGet, "/api/companies/web-search", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, ctrl.WebSearchCompanies, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestCompanyRelationController_WebSearchCompanies_BudgetExceeded(t *testing.T) {
	ctrl := newValidatedRelationController(openai.NewWithBaseURL("http://127.0.0.1:1", "gpt-4o-mini"), denyRelationSearchBudget{})
	req := httptest.NewRequest(http.MethodGet, "/api/companies/web-search?q=架空電機", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, ctrl.WebSearchCompanies, testsupport.NewCtx(req, rec), http.StatusTooManyRequests)
	if strings.Contains(rec.Body.String(), "budget exceeded") {
		t.Fatalf("予算超過の内部文を返した: %s", rec.Body.String())
	}
}

func TestCompanyRelationController_WebSearchCompanies_UpstreamFailureHidesBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "SECRET_UPSTREAM_BODY", http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)

	ctrl := newValidatedRelationController(openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"), nil)
	req := httptest.NewRequest(http.MethodGet, "/api/companies/web-search?q=架空電機", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, ctrl.WebSearchCompanies, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	if strings.Contains(rec.Body.String(), "SECRET_UPSTREAM_BODY") {
		t.Fatalf("上流の本文を返した: %s", rec.Body.String())
	}
}

func TestCompanyRelationController_WebSearchCompanies_NoCandidates(t *testing.T) {
	const body = `{"output_text":"{\"exists\":false,\"canonical_name\":\"\",\"evidence_urls\":[],\"confidence\":\"low\",\"description\":\"\"}"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	ctrl := newValidatedRelationController(openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"), nil)
	req := httptest.NewRequest(http.MethodGet, "/api/companies/web-search?q=存在しない企業XYZ", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, ctrl.WebSearchCompanies, testsupport.NewCtx(req, rec), http.StatusOK)
	var payload struct {
		Results []any `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Results) != 0 {
		t.Fatalf("候補なしを期待: %s", rec.Body.String())
	}
}

func TestCompanyRelationController_GetInterviewHints_Success(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetCompaniesFiltered", 20, 0, "", "テスト株式会社", "").Return([]models.Company{
		{ID: 1, Name: "テスト株式会社", Description: "会社概要", WebsiteURL: "https://example.com"},
	}, int64(1), nil)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/company/hints" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"style_tags":["論理重視"],"top_questions":["志望動機は？"]}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RAG_REVIEW_URL", srv.URL)
	_ = os.Unsetenv("RAG_REVIEW_TOKEN")

	req := httptest.NewRequest(http.MethodPost, "/api/companies/interview-hints", strings.NewReader(`{"company_name":"テスト株式会社","position":"エンジニア"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetInterviewHints, testsupport.NewCtx(req, rec), http.StatusOK)

	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if _, ok := payload["company_brief"]; !ok {
		t.Fatalf("company_brief が無い: %s", rec.Body.String())
	}
	repo.AssertExpectations(t)
}

func TestCompanyRelationController_ValidateCompany_BudgetExceededHidesSentinel(t *testing.T) {
	ctrl := newValidatedRelationController(openai.NewWithBaseURL("http://127.0.0.1:1", "gpt-4o-mini"), denyRelationSearchBudget{})
	req := httptest.NewRequest(http.MethodPost, "/api/companies/validate", strings.NewReader(`{"query":"架空電機"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, ctrl.ValidateCompany, testsupport.NewCtx(req, rec), http.StatusTooManyRequests)
	if strings.Contains(rec.Body.String(), "budget exceeded") || strings.Contains(rec.Body.String(), "127.0.0.1") {
		t.Fatalf("内部情報を返した: %s", rec.Body.String())
	}
}

// SOCAIAGENT-827: 法人番号が未解決の企業は公開 API で AI 由来の項目を返さない。
func TestCompanyRelationController_GetCompanyByID_法人番号未解決は基本情報のみ(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetCompanyByID", uint(1)).Return(&models.Company{Name: "未特定社", Location: "東京都", Description: "AI説明", Culture: "AI文化", IsVerified: true}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/companies/1", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCompanyByID, ctx, http.StatusOK)
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["basic_only"] != true || got["name"] != "未特定社" || got["location"] != "東京都" || got["description"] != "" || got["culture"] != "" {
		t.Fatalf("basic-only になっていない: %v", got)
	}
}

func TestCompanyRelationController_GetCompanyByID_法人番号解決済みは全項目(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetCompanyByID", uint(1)).Return(&models.Company{Name: "特定済み社", CorporateNumber: "1234567890123", Description: "説明"}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/companies/1", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCompanyByID, ctx, http.StatusOK)
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["basic_only"]; ok || got["description"] != "説明" {
		t.Fatalf("解決済みは変えない: %v", got)
	}
}

func TestCompanyRelationController_GetCompanies_法人番号未解決は基本情報のみ(t *testing.T) {
	repo := &mocks.CompanyRelationQueryRepositoryMock{}
	repo.On("GetCompaniesFiltered", 10, 0, "", "", "").Return([]models.Company{
		{Name: "未特定社", Description: "AI説明"},
		{Name: "特定済み社", CorporateNumber: "1234567890123", Description: "説明"},
	}, int64(2), nil)

	req := httptest.NewRequest(http.MethodGet, "/api/companies", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCompanies, testsupport.NewCtx(req, rec), http.StatusOK)
	var got struct {
		Companies []map[string]any `json:"companies"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Companies) != 2 {
		t.Fatalf("err=%v body=%s", err, rec.Body.String())
	}
	if got.Companies[0]["description"] != "" || got.Companies[0]["basic_only"] != true || got.Companies[1]["description"] != "説明" {
		t.Fatalf("%v", got.Companies)
	}
}

func TestCompanyRelationController_GetInterviewHints_ChecksBudgetBeforeRAG(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
	}{
		{"上限超過", usagectx.ErrAIBudgetExceeded, http.StatusTooManyRequests},
		{"予算取得失敗", usagectx.ErrAIBudgetUnavailable, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &mocks.CompanyRelationQueryRepositoryMock{}
			repo.On("GetCompaniesFiltered", 20, 0, "", "テスト株式会社", "").Return(nil, int64(0), nil).Maybe()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				t.Error("予算判定に失敗した場合はRAGを呼び出さない")
				w.WriteHeader(http.StatusInternalServerError)
			}))
			t.Cleanup(srv.Close)
			t.Setenv("RAG_REVIEW_URL", srv.URL)
			req := httptest.NewRequest(http.MethodPost, "/api/companies/interview-hints", strings.NewReader(`{"company_name":"テスト株式会社"}`))
			req.Header.Set("Content-Type", "application/json")
			req = req.WithContext(usagectx.WithAIBudgetCheck(req.Context(), func(context.Context) error {
				return tc.err
			}))
			testsupport.AssertStatus(t, newCompanyRelationController(repo).GetInterviewHints, testsupport.NewCtx(req, httptest.NewRecorder()), tc.status)
		})
	}
}

// SOCAIAGENT-1082: RAG が返した面接ヒントの使用量を機能名付きで記録し、公開の応答には出さない。
func TestCompanyRelationController_GetInterviewHints_RecordsRAGUsage(t *testing.T) {
	cases := []struct {
		name      string
		body      string
		wantCalls int
	}{
		{"AI を呼んだら記録する", `{"style_tags":["論理重視"],"top_questions":["志望動機は？"],"usage":{"model":"gpt-test","prompt_tokens":30,"completion_tokens":10,"calls":1}}`, 1},
		{"覚えた結果（usage なし）は記録しない", `{"style_tags":["論理重視"],"top_questions":["志望動機は？"],"cached":true}`, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &mocks.CompanyRelationQueryRepositoryMock{}
			repo.On("GetCompaniesFiltered", 20, 0, "", "テスト株式会社", "").Return([]models.Company{
				{ID: 1, Name: "テスト株式会社", Description: "会社概要"},
			}, int64(1), nil)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(c.body))
			}))
			t.Cleanup(srv.Close)
			t.Setenv("RAG_REVIEW_URL", srv.URL)

			var got []openai.Usage
			cli := &openai.Client{OnUsage: func(u openai.Usage) { got = append(got, u) }}
			ctrl := companycontrollers.NewCompanyRelationController(repo, cli)

			req := httptest.NewRequest(http.MethodPost, "/api/companies/interview-hints", strings.NewReader(`{"company_name":"テスト株式会社","position":"エンジニア"}`))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, ctrl.GetInterviewHints, testsupport.NewCtx(req, rec), http.StatusOK)

			if len(got) != c.wantCalls {
				t.Fatalf("記録 = %d 件, want %d", len(got), c.wantCalls)
			}
			if c.wantCalls > 0 && (got[0].Feature != usagectx.FeatureInterviewHints || got[0].PromptTokens != 30) {
				t.Fatalf("記録 = %+v", got[0])
			}
			if strings.Contains(rec.Body.String(), "usage") {
				t.Fatalf("公開の応答に usage を出している: %s", rec.Body.String())
			}
		})
	}
}

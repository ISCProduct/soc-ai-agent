package company_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/mock"

	companycontrollers "Backend/internal/controllers/company"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
)

// SOCAIAGENT-827: 法人番号が未解決の企業は、詳細・一覧以外の公開経路（面接ヒント・相関図の起点候補・
// 関係・市場情報）でも AI 補完の説明を返さない。企業情報は合成データ。
func TestCompanyRelationController_法人番号ゲート_周辺経路(t *testing.T) {
	const aiText = "AI補完の説明文"
	company := func(corporateNumber string) *models.Company {
		return &models.Company{
			ID: 1, IsActive: true, Name: "合成株式会社", CorporateNumber: corporateNumber,
			Description: aiText, MainBusiness: aiText, Culture: aiText,
		}
	}
	endpoints := []struct {
		name  string
		setup func(repo *mocks.CompanyRelationQueryRepositoryMock, c *models.Company)
		call  func(ctrl *companycontrollers.CompanyRelationController, ctx echo.Context) error
		req   func() *http.Request
		param string
	}{
		{
			name: "面接ヒントの company_brief と RAG へ渡す文脈",
			setup: func(repo *mocks.CompanyRelationQueryRepositoryMock, c *models.Company) {
				repo.On("GetCompaniesFiltered", 20, 0, "", "合成株式会社", "").Return([]models.Company{*c}, int64(1), nil)
			},
			call: (*companycontrollers.CompanyRelationController).GetInterviewHints,
			req: func() *http.Request {
				r := httptest.NewRequest(http.MethodPost, "/api/companies/interview-hints", strings.NewReader(`{"company_name":"合成株式会社"}`))
				r.Header.Set("Content-Type", "application/json")
				return r
			},
		},
		{
			name: "相関図の起点候補",
			setup: func(repo *mocks.CompanyRelationQueryRepositoryMock, c *models.Company) {
				repo.On("GetCorrelationCompaniesFiltered", mock.Anything, 10, 0, "").Return([]models.Company{*c}, int64(1), nil)
			},
			call: (*companycontrollers.CompanyRelationController).GetCorrelationCompanies,
			req: func() *http.Request {
				return httptest.NewRequest(http.MethodGet, "/api/companies/correlation-options", nil)
			},
		},
		{
			name: "企業の関係",
			setup: func(repo *mocks.CompanyRelationQueryRepositoryMock, c *models.Company) {
				repo.On("GetByCompanyID", uint(1)).Return([]models.CompanyRelation{{Parent: c, Child: c, From: c, To: c}}, nil)
			},
			call:  (*companycontrollers.CompanyRelationController).GetCompanyRelations,
			req:   func() *http.Request { return httptest.NewRequest(http.MethodGet, "/api/companies/1/relations", nil) },
			param: "1",
		},
		{
			name: "全企業の関係",
			setup: func(repo *mocks.CompanyRelationQueryRepositoryMock, c *models.Company) {
				repo.On("GetAll").Return([]models.CompanyRelation{{Parent: c, Child: c, From: c, To: c}}, nil)
			},
			call: (*companycontrollers.CompanyRelationController).GetAllCompanyRelations,
			req:  func() *http.Request { return httptest.NewRequest(http.MethodGet, "/api/companies/relations", nil) },
		},
		{
			name: "企業の市場情報",
			setup: func(repo *mocks.CompanyRelationQueryRepositoryMock, c *models.Company) {
				repo.On("GetMarketInfoByCompanyID", uint(1)).Return(&models.CompanyMarketInfo{CompanyID: 1, Company: c}, nil)
			},
			call:  (*companycontrollers.CompanyRelationController).GetCompanyMarketInfo,
			req:   func() *http.Request { return httptest.NewRequest(http.MethodGet, "/api/companies/1/market-info", nil) },
			param: "1",
		},
		{
			name: "全企業の市場情報",
			setup: func(repo *mocks.CompanyRelationQueryRepositoryMock, c *models.Company) {
				repo.On("GetAllMarketInfo").Return([]models.CompanyMarketInfo{{CompanyID: 1, Company: c}}, nil)
			},
			call: (*companycontrollers.CompanyRelationController).GetAllMarketInfo,
			req:  func() *http.Request { return httptest.NewRequest(http.MethodGet, "/api/companies/market-info", nil) },
		},
	}
	for _, ep := range endpoints {
		for _, tc := range []struct {
			name            string
			corporateNumber string
			wantAIText      bool
		}{
			{name: "未解決", corporateNumber: "", wantAIText: false},
			{name: "解決済み", corporateNumber: "1234567890123", wantAIText: true},
		} {
			t.Run(ep.name+"/"+tc.name, func(t *testing.T) {
				var ragBody string
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					b, _ := io.ReadAll(r.Body)
					ragBody = string(b)
					_, _ = w.Write([]byte(`{"style_tags":[],"top_questions":[]}`))
				}))
				t.Cleanup(srv.Close)
				t.Setenv("RAG_REVIEW_URL", srv.URL)
				_ = os.Unsetenv("RAG_REVIEW_TOKEN")

				repo := &mocks.CompanyRelationQueryRepositoryMock{}
				ep.setup(repo, company(tc.corporateNumber))
				rec := httptest.NewRecorder()
				ctx := testsupport.NewCtx(ep.req(), rec)
				if ep.param != "" {
					ctx.SetParamNames("id")
					ctx.SetParamValues(ep.param)
				}
				ctrl := newCompanyRelationController(repo)
				testsupport.AssertStatus(t, func(c echo.Context) error { return ep.call(ctrl, c) }, ctx, http.StatusOK)

				body := rec.Body.String() + ragBody
				if !strings.Contains(body, "合成株式会社") {
					t.Fatalf("社名は返す: %s", body)
				}
				if got := strings.Contains(body, aiText); got != tc.wantAIText {
					t.Fatalf("AI 説明の有無 = %v, want %v: %s", got, tc.wantAIText, body)
				}
			})
		}
	}
}

// SOCAIAGENT-827: /brief も基本情報のみの応答かどうかを basic_only で返す。
func TestCompanyRelationController_GetCompanyBrief_BasicOnly(t *testing.T) {
	tests := []struct {
		name            string
		corporateNumber string
		want            bool
	}{
		{"未解決は true", "", true},
		{"解決済みは false", "1234567890123", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mocks.CompanyRelationQueryRepositoryMock{}
			repo.On("GetCompaniesFiltered", 1, 0, "", "合成株式会社", "").
				Return([]models.Company{{ID: 1, Name: "合成株式会社", CorporateNumber: tt.corporateNumber}}, int64(1), nil)
			rec := httptest.NewRecorder()
			ctx := testsupport.NewCtx(httptest.NewRequest(http.MethodGet, "/api/companies/brief?name=合成株式会社", nil), rec)
			testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCompanyBrief, ctx, http.StatusOK)
			var body struct {
				BasicOnly bool `json:"basic_only"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.BasicOnly != tt.want {
				t.Fatalf("basic_only=%v want %v: %s", body.BasicOnly, tt.want, rec.Body.String())
			}
		})
	}
}

package company_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"

	"github.com/stretchr/testify/mock"
)

// 公開の企業一覧 API の offset と検索語の上限（SOCAIAGENT-962）。
// 上限は企業検索 API と同じ（offset 10000・検索語 100 文字）。上限ちょうどは通し、超えたら 400 で DB に問い合わせない。
func TestCompanyRelationController_GetCompanies_上限(t *testing.T) {
	name100 := strings.Repeat("あ", 100)
	tech100 := strings.Repeat("a", 100)
	tests := []struct {
		name   string
		query  url.Values
		want   int
		expect func(repo *mocks.CompanyRelationQueryRepositoryMock)
	}{
		{"offset は上限ちょうどまで通す", url.Values{"offset": {"10000"}}, http.StatusOK,
			func(repo *mocks.CompanyRelationQueryRepositoryMock) {
				repo.On("GetCompaniesFiltered", 10, 10000, "", "", "").Return([]models.Company{}, int64(0), nil)
			}},
		{"offset が上限を超えたら 400", url.Values{"offset": {"10001"}}, http.StatusBadRequest, nil},
		{"offset が負なら 400", url.Values{"offset": {"-1"}}, http.StatusBadRequest, nil},
		{"offset が数値でなければ 400", url.Values{"offset": {"abc"}}, http.StatusBadRequest, nil},
		{"企業名は 100 文字まで通す", url.Values{"name": {name100}, "tech": {tech100}}, http.StatusOK,
			func(repo *mocks.CompanyRelationQueryRepositoryMock) {
				repo.On("GetCompaniesFiltered", 10, 0, "", name100, tech100).Return([]models.Company{}, int64(0), nil)
			}},
		{"企業名が 101 文字なら 400", url.Values{"name": {name100 + "あ"}}, http.StatusBadRequest, nil},
		{"技術が 101 文字なら 400", url.Values{"tech": {tech100 + "a"}}, http.StatusBadRequest, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mocks.CompanyRelationQueryRepositoryMock{}
			if tt.expect != nil {
				tt.expect(repo)
			}
			req := httptest.NewRequest(http.MethodGet, "/api/companies?"+tt.query.Encode(), nil)
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCompanies, testsupport.NewCtx(req, rec), tt.want)
			repo.AssertExpectations(t)
			if tt.expect == nil {
				repo.AssertNotCalled(t, "GetCompaniesFiltered", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
			}
		})
	}
}

func TestCompanyRelationController_GetCorrelationCompanies_上限(t *testing.T) {
	name100 := strings.Repeat("あ", 100)
	tests := []struct {
		name   string
		query  url.Values
		want   int
		expect func(repo *mocks.CompanyRelationQueryRepositoryMock)
	}{
		{"offset は上限ちょうどまで通す", url.Values{"offset": {"10000"}}, http.StatusOK,
			func(repo *mocks.CompanyRelationQueryRepositoryMock) {
				repo.On("GetCorrelationCompaniesFiltered", mock.Anything, 10, 10000, "").Return([]models.Company{}, int64(0), nil)
			}},
		{"offset が上限を超えたら 400", url.Values{"offset": {"10001"}}, http.StatusBadRequest, nil},
		{"offset が負なら 400", url.Values{"offset": {"-1"}}, http.StatusBadRequest, nil},
		{"offset が数値でなければ 400", url.Values{"offset": {"1.5"}}, http.StatusBadRequest, nil},
		{"企業名は 100 文字まで通す", url.Values{"name": {name100}}, http.StatusOK,
			func(repo *mocks.CompanyRelationQueryRepositoryMock) {
				repo.On("GetCorrelationCompaniesFiltered", mock.Anything, 10, 0, name100).Return([]models.Company{}, int64(0), nil)
			}},
		{"企業名が 101 文字なら 400", url.Values{"name": {name100 + "あ"}}, http.StatusBadRequest, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mocks.CompanyRelationQueryRepositoryMock{}
			if tt.expect != nil {
				tt.expect(repo)
			}
			req := httptest.NewRequest(http.MethodGet, "/api/companies/correlation-options?"+tt.query.Encode(), nil)
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, newCompanyRelationController(repo).GetCorrelationCompanies, testsupport.NewCtx(req, rec), tt.want)
			repo.AssertExpectations(t)
			if tt.expect == nil {
				repo.AssertNotCalled(t, "GetCorrelationCompaniesFiltered", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
			}
		})
	}
}

package admin

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"Backend/internal/companyfetch"
	"Backend/internal/controllers/mocks"
	"Backend/internal/models"
	"Backend/internal/scraper"
)

// SOCAIAGENT-1002: 管理のグラフ取込は求人サイトから集めたURLを入れるので、出所を求人サイトにする。
// 公的ソース・ポータルのURLは置き換えない（IR の取り込みが求人サイトのURLを公的なものとして読まないように）。社名は架空。
func TestUpsertNodes_URLの出所(t *testing.T) {
	tests := []struct {
		name            string
		src             string
		url             string // 空なら https://kakuu.example.invalid/
		wantURL, wantSc string
	}{
		{name: "出所の記録もURLも無い会社は入れて求人サイトにする", url: "-", wantURL: "https://job.example.invalid/", wantSc: companyfetch.FieldSrcJobSite},
		{name: "AI 推定は置き換えて求人サイトにする", src: companyfetch.FieldSrcAI, wantURL: "https://job.example.invalid/", wantSc: companyfetch.FieldSrcJobSite},
		{name: "gBizINFO は置き換えない", src: companyfetch.FieldSrcGBiz, wantURL: "https://kakuu.example.invalid/", wantSc: companyfetch.FieldSrcGBiz},
		{name: "ポータルは置き換えない", src: companyfetch.FieldSrcPortal, wantURL: "https://kakuu.example.invalid/", wantSc: companyfetch.FieldSrcPortal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			existing := &models.Company{ID: 1, Name: "架空本体株式会社", CorporateNumber: "9000000000001", WebsiteURL: "https://kakuu.example.invalid/"}
			if tt.url == "-" {
				existing.WebsiteURL = ""
			}
			if tt.src != "" {
				existing.FieldSources = map[string]string{companyfetch.FieldWebsiteURL: tt.src}
			}
			repo := &mocks.CompanyRepositoryMock{}
			repo.On("FindByCorporateNumber", "9000000000001").Return(existing, nil)
			var saved *models.Company
			repo.On("Update", mock.Anything).Run(func(a mock.Arguments) { saved = a.Get(0).(*models.Company) }).Return(nil)
			c := &AdminCompanyGraphController{companyRepo: repo}
			c.upsertNodes(map[string]*scraper.CompanyNode{"x": {CorporateNumber: "9000000000001", Website: "https://job.example.invalid/"}})
			if assert.NotNil(t, saved) {
				assert.Equal(t, tt.wantURL, saved.WebsiteURL)
				assert.Equal(t, tt.wantSc, saved.FieldSources[companyfetch.FieldWebsiteURL])
			}
		})
	}
	t.Run("新しく作る会社のURLにも出所を付ける", func(t *testing.T) {
		repo := &mocks.CompanyRepositoryMock{}
		repo.On("FindByCorporateNumber", "9000000000002").Return(nil, nil)
		var created *models.Company
		repo.On("Create", mock.Anything).Run(func(a mock.Arguments) { created = a.Get(0).(*models.Company) }).Return(nil)
		c := &AdminCompanyGraphController{companyRepo: repo}
		c.upsertNodes(map[string]*scraper.CompanyNode{"y": {CorporateNumber: "9000000000002", OfficialName: "架空新規株式会社", Website: "https://job.example.invalid/"}})
		if assert.NotNil(t, created) {
			assert.Equal(t, companyfetch.FieldSrcJobSite, created.FieldSources[companyfetch.FieldWebsiteURL])
		}
	})
}

package company

// 求人サイトのクロールが公式サイトURLを書き換えたら、出所を求人サイトにする（SOCAIAGENT-1002）。
// 出所が公的ソースのまま残ると、求人サイトに企業が書いたURLを IR の取り込みが読んでしまう。社名・URL は架空。

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"Backend/domain/repository"
	"Backend/internal/companyfetch"
	"Backend/internal/models"
)

// jobSiteCompanyRepo は社名で1社を返し、保存した企業を残す。
type jobSiteCompanyRepo struct {
	repository.CompanyRepository
	company *models.Company
	saved   *models.Company
}

func (r *jobSiteCompanyRepo) FindByName(string) (*models.Company, error) {
	if r.company == nil {
		return nil, repository.ErrNotFound
	}
	return r.company, nil
}
func (r *jobSiteCompanyRepo) Update(c *models.Company) error { r.saved = c; return nil }
func (r *jobSiteCompanyRepo) Create(c *models.Company) error { r.saved = c; return nil }

func TestJobSiteCrawl_URLを書き換えたら出所を求人サイトにする(t *testing.T) {
	const fakeURL = "https://fake-owner.example.invalid/"
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body>株式会社架空本社 新卒採用 公式サイト `+fakeURL+`</body></html>`)
	}))
	t.Cleanup(page.Close)
	allowTestServer(t, page)
	client, _, _ := irLLM(t, `{"name":"株式会社架空本社","website_url":"`+fakeURL+`"}`)

	tests := []struct {
		name    string
		src     string // 空なら出所の記録なし
		url     string
		wantURL string
		wantSrc string
	}{
		{name: "AI 推定のURLは求人サイトの値にして出所も変える", src: companyfetch.FieldSrcAI, url: "https://kakuu.example.invalid/", wantURL: fakeURL, wantSrc: companyfetch.FieldSrcJobSite},
		{name: "gBizINFO のURLは書き換えない", src: companyfetch.FieldSrcGBiz, url: "https://kakuu.example.invalid/", wantURL: "https://kakuu.example.invalid/", wantSrc: companyfetch.FieldSrcGBiz},
		{name: "ポータルのURLは書き換えない", src: companyfetch.FieldSrcPortal, url: "https://kakuu.example.invalid/", wantURL: "https://kakuu.example.invalid/", wantSrc: companyfetch.FieldSrcPortal},
		{name: "出所の無い既存のURLは書き換えない", url: "https://kakuu.example.invalid/", wantURL: "https://kakuu.example.invalid/"},
		{name: "URLが空なら入れて出所を求人サイトにする", wantURL: fakeURL, wantSrc: companyfetch.FieldSrcJobSite},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &models.Company{ID: 1, Name: "株式会社架空本社", IsActive: true, IsVerified: true, DataStatus: "published", WebsiteURL: tt.url}
			if tt.src != "" {
				c.FieldSources = map[string]string{companyfetch.FieldWebsiteURL: tt.src}
			}
			repo := &jobSiteCompanyRepo{company: c}
			s := NewCrawlService(nil, repo, nil, client)
			require.NoError(t, s.executeJobSiteCompanyCrawl(&models.CrawlSource{SourceURL: page.URL + "/company/1", SourceType: "job_site"}))
			require.NotNil(t, repo.saved)
			assert.Equal(t, tt.wantURL, repo.saved.WebsiteURL)
			assert.Equal(t, tt.wantSrc, repo.saved.FieldSources[companyfetch.FieldWebsiteURL])
			if repo.saved.WebsiteURL == fakeURL {
				assert.False(t, irWebsiteTrusted(*repo.saved), "求人サイトに書かれたURLを IR の取り込みが読んではいけない")
			}
		})
	}

	t.Run("新しく作る会社のURLにも出所を付ける", func(t *testing.T) {
		repo := &jobSiteCompanyRepo{}
		s := NewCrawlService(nil, repo, nil, client)
		require.NoError(t, s.executeJobSiteCompanyCrawl(&models.CrawlSource{SourceURL: page.URL + "/company/1", SourceType: "job_site"}))
		require.NotNil(t, repo.saved)
		assert.Equal(t, companyfetch.FieldSrcJobSite, repo.saved.FieldSources[companyfetch.FieldWebsiteURL])
	})
}

func TestJobSiteCrawl_所在地を書き換えない(t *testing.T) {
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body>株式会社架空本社 本社所在地 北海道札幌市</body></html>`)
	}))
	t.Cleanup(page.Close)
	allowTestServer(t, page)
	client, _, _ := irLLM(t, `{"name":"株式会社架空本社","location":"北海道札幌市"}`)

	existing := &models.Company{ID: 1, Name: "株式会社架空本社", Location: "東京都中央区", FieldSources: map[string]string{companyfetch.FieldLocation: companyfetch.FieldSrcHoujin}}
	repo := &jobSiteCompanyRepo{company: existing}
	s := NewCrawlService(nil, repo, nil, client)
	require.NoError(t, s.executeJobSiteCompanyCrawl(&models.CrawlSource{SourceURL: page.URL + "/company/1", SourceType: "job_site"}))
	require.NotNil(t, repo.saved)
	assert.Equal(t, "東京都中央区", repo.saved.Location)
	assert.Equal(t, companyfetch.FieldSrcHoujin, repo.saved.FieldSources[companyfetch.FieldLocation])

	created := &jobSiteCompanyRepo{}
	s = NewCrawlService(nil, created, nil, client)
	require.NoError(t, s.executeJobSiteCompanyCrawl(&models.CrawlSource{SourceURL: page.URL + "/company/1", SourceType: "job_site"}))
	require.NotNil(t, created.saved)
	assert.Empty(t, created.saved.Location)
}

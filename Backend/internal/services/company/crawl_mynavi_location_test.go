package company

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"Backend/internal/companyfetch"
	"Backend/internal/models"
)

func TestMynaviCrawl_所在地を書き換えない(t *testing.T) {
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><h1 class="companyName">株式会社架空本社</h1><table class="companyInfoTable"><tr><th>本社所在地</th><td>北海道札幌市</td></tr></table></body></html>`)
	}))
	t.Cleanup(page.Close)
	allowTestServer(t, page)

	existing := &models.Company{ID: 1, Name: "株式会社架空本社", Location: "東京都中央区", FieldSources: map[string]string{companyfetch.FieldLocation: companyfetch.FieldSrcHoujin}}
	repo := &jobSiteCompanyRepo{company: existing}
	s := NewCrawlService(nil, repo, nil, nil)
	require.NoError(t, s.executeMynaviCompanyCrawl(&models.CrawlSource{SourceURL: page.URL, SourceType: "mynavi"}))
	require.NotNil(t, repo.saved)
	assert.Equal(t, "東京都中央区", repo.saved.Location)

	created := &jobSiteCompanyRepo{}
	s = NewCrawlService(nil, created, nil, nil)
	require.NoError(t, s.executeMynaviCompanyCrawl(&models.CrawlSource{SourceURL: page.URL, SourceType: "mynavi"}))
	require.NotNil(t, created.saved)
	assert.Empty(t, created.saved.Location)
}

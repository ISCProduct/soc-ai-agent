package company

// 管理の「確定して保存」（confirm-info。職員も呼べる）で公式サイトURLを変えたら、元の出所を消す（SOCAIAGENT-1002）。
// クライアントが送る field_sources は信じない（出所を gbizinfo と偽って IR の取り込みに読ませられないように）。URL は架空。

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"Backend/domain/repository"
	"Backend/internal/companyfetch"
	"Backend/internal/models"
)

type confirmCompanyRepo struct {
	repository.CompanyRepository
	company *models.Company
}

func (r *confirmCompanyRepo) FindByID(uint) (*models.Company, error) { return r.company, nil }
func (r *confirmCompanyRepo) Update(c *models.Company) error         { r.company = c; return nil }

func TestConfirmAndSave_URLの出所(t *testing.T) {
	const official, other = "https://kakuu.example.invalid/", "https://other.example.invalid/"
	tests := []struct {
		name    string
		result  CompanyInfoResult
		wantURL string
		wantSrc string
	}{
		{name: "出所なしで別のURLを確定したら出所を消す", result: CompanyInfoResult{WebsiteURL: other}, wantURL: other},
		{name: "出所を gbizinfo と偽っても gbizinfo にならない",
			result:  CompanyInfoResult{WebsiteURL: other, FieldSources: map[string]string{companyfetch.FieldWebsiteURL: companyfetch.FieldSrcGBiz}},
			wantURL: other},
		{name: "同じURLなら出所を残す", result: CompanyInfoResult{WebsiteURL: official}, wantURL: official, wantSrc: companyfetch.FieldSrcGBiz},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &confirmCompanyRepo{company: &models.Company{ID: 1, Name: "株式会社架空本社", IsActive: true, WebsiteURL: official,
				FieldSources: map[string]string{companyfetch.FieldWebsiteURL: companyfetch.FieldSrcGBiz, companyfetch.FieldLocation: companyfetch.FieldSrcHoujin}}}
			f := NewCompanyInfoFetcher(repo, nil)
			result := tt.result
			_, err := f.ConfirmAndSave(1, &result)
			require.NoError(t, err)
			assert.Equal(t, tt.wantURL, repo.company.WebsiteURL)
			assert.Equal(t, tt.wantSrc, repo.company.FieldSources[companyfetch.FieldWebsiteURL])
			assert.Equal(t, companyfetch.FieldSrcHoujin, repo.company.FieldSources[companyfetch.FieldLocation], "送っていない項目の出所は残す")
			if repo.company.WebsiteURL == other {
				assert.False(t, irWebsiteTrusted(*repo.company), "職員が確定したURLを IR の取り込みが公的なものとして読んではいけない")
			}
		})
	}
}

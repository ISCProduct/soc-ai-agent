package admin_test

// SOCAIAGENT-827 法人番号の候補検索（自動確定しない・外部呼び出しは1回）。

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/services/houjinbangou"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type fakeHoujin struct {
	enabled bool
	corps   []houjinbangou.Corporation
	err     error
	calls   int
	gotName string
}

func (f *fakeHoujin) Enabled() bool { return f.enabled }
func (f *fakeHoujin) SearchByName(_ context.Context, name string) ([]houjinbangou.Corporation, error) {
	f.calls++
	f.gotName = name
	return f.corps, f.err
}

func TestAdminCompanyController_CorporateNumberCandidates(t *testing.T) {
	osaka := houjinbangou.Corporation{CorporateNumber: "1", Name: "合成社", PrefectureName: "大阪府", CityName: "大阪市"}
	tokyo := houjinbangou.Corporation{CorporateNumber: "2", Name: "合成社", PrefectureName: "東京都", CityName: "渋谷区"}
	tests := []struct {
		name      string
		fake      *fakeHoujin
		wantCode  int
		wantNums  []string
		wantCalls int
	}{
		{"候補複数は所在地一致が先頭", &fakeHoujin{enabled: true, corps: []houjinbangou.Corporation{osaka, tokyo}}, 200, []string{"2", "1"}, 1},
		{"0件は空配列", &fakeHoujin{enabled: true}, 200, []string{}, 1},
		{"APP_ID 無しは503で外部を呼ばない", &fakeHoujin{enabled: false}, 503, nil, 0},
		{"外部エラーは502", &fakeHoujin{enabled: true, err: errors.New("boom")}, 502, nil, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mocks.CompanyRepositoryMock{}
			repo.On("FindByID", uint(1)).Return(&models.Company{Name: "合成社", Location: "東京都渋谷区1-1"}, nil)
			ctrl := admincontrollers.NewAdminCompanyController(repo, &mocks.AuditLogServiceMock{}, nil)
			ctrl.SetCorporateNumberSearcher(tt.fake)

			rec := httptest.NewRecorder()
			ctx := testsupport.NewCtx(httptest.NewRequest(http.MethodGet, "/", nil), rec)
			ctx.SetParamNames("id")
			ctx.SetParamValues("1")
			testsupport.AssertStatus(t, ctrl.CorporateNumberCandidates, ctx, tt.wantCode)
			require.Equal(t, tt.wantCalls, tt.fake.calls)
			if tt.wantCode != 200 {
				return
			}
			var body struct {
				Candidates []struct {
					CorporateNumber string `json:"corporate_number"`
				} `json:"candidates"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			nums := []string{}
			for _, c := range body.Candidates {
				nums = append(nums, c.CorporateNumber)
			}
			require.Equal(t, tt.wantNums, nums)
		})
	}
}

// 企業が無いときだけ 404。DB 障害は 500 で返し、外部 API は呼ばない。
func TestAdminCompanyController_CorporateNumberCandidates_FindError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantCode int
	}{
		{"企業が無いは404", gorm.ErrRecordNotFound, http.StatusNotFound},
		{"DB障害は500", errors.New("db down"), http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mocks.CompanyRepositoryMock{}
			repo.On("FindByID", uint(1)).Return(nil, tt.err)
			ctrl := admincontrollers.NewAdminCompanyController(repo, &mocks.AuditLogServiceMock{}, nil)
			fake := &fakeHoujin{enabled: true}
			ctrl.SetCorporateNumberSearcher(fake)
			ctx := testsupport.NewCtx(httptest.NewRequest(http.MethodGet, "/", nil), httptest.NewRecorder())
			ctx.SetParamNames("id")
			ctx.SetParamValues("1")
			testsupport.AssertStatus(t, ctrl.CorporateNumberCandidates, ctx, tt.wantCode)
			require.Zero(t, fake.calls)
		})
	}
}

package company_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"Backend/internal/controllers/mocks"
	"Backend/internal/models"
	"Backend/internal/services/company"
	"Backend/internal/services/houjinbangou"
)

// 登記照合の状態の決め方（SOCAIAGENT-617）。
func TestClassifyRegistry(t *testing.T) {
	tests := []struct {
		name string
		corp *houjinbangou.Corporation
		want string
	}{
		{name: "登記に見つからない", corp: nil, want: models.RegistryStatusUnverified},
		{name: "商号が一致する株式会社", corp: &houjinbangou.Corporation{Name: "株式会社テスト", Kind: "301"}, want: models.RegistryStatusVerified},
		{name: "法人格の表記の位置が違っても一致", corp: &houjinbangou.Corporation{Name: "テスト株式会社", Kind: "301"}, want: models.RegistryStatusVerified},
		{name: "商号が一致しない（法人番号の誤り）", corp: &houjinbangou.Corporation{Name: "株式会社べつの会社", Kind: "301"}, want: models.RegistryStatusUnverified},
		{name: "登記が閉鎖されている", corp: &houjinbangou.Corporation{Name: "株式会社テスト", Kind: "301", CloseDate: "2024-03-31"}, want: models.RegistryStatusUnverified},
		{name: "外国会社等", corp: &houjinbangou.Corporation{Name: "株式会社テスト", Kind: "401"}, want: models.RegistryStatusForeign},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, company.ClassifyRegistry("株式会社テスト", tt.corp))
		})
	}
}

// fakeRegistryFinder は法人番号ごとの登記を返す。errFor の番号は通信の失敗にする。
type fakeRegistryFinder struct {
	byNumber map[string]*houjinbangou.Corporation
	errFor   string
	calls    []string
}

func (f *fakeRegistryFinder) Enabled() bool { return true }
func (f *fakeRegistryFinder) FindByNumber(_ context.Context, n string) (*houjinbangou.Corporation, error) {
	f.calls = append(f.calls, n)
	if n == f.errFor {
		return nil, errors.New("国税庁 API の障害")
	}
	return f.byNumber[n], nil
}

// 検査用数字の正しい法人番号（houjinbangou.ValidateNumber を通る。実在の法人ではない）
const (
	numA = "8000000000001"
	numB = "7000000000002"
	numC = "6000000000003"
	numD = "5000000000004"
)

// 登記照合の日次ジョブ: 登記を引いて状態を書く。通信の失敗では状態を変えない。法人番号の無い企業は問い合わせない。
func TestCrawlService_VerifyRegistry(t *testing.T) {
	companies := []models.Company{ // FindAllActive と同じく ID の降順
		{ID: 7, Name: "株式会社障害", IsActive: true, CorporateNumber: numD, RegistryStatus: models.RegistryStatusVerified},
		{ID: 6, Name: "番号なしで照合済み", IsActive: true, RegistryStatus: models.RegistryStatusVerified},
		{ID: 5, Name: "番号なし", IsActive: true},
		{ID: 4, Name: "ゲスト投稿", IsActive: true, IsGuestEntry: true, CorporateNumber: numA},
		{ID: 3, Name: "Foreign Inc.", IsActive: true, CorporateNumber: numC},
		{ID: 2, Name: "株式会社閉鎖", IsActive: true, CorporateNumber: numB},
		{ID: 1, Name: "株式会社テスト", IsActive: true, CorporateNumber: numA},
	}
	finder := &fakeRegistryFinder{
		byNumber: map[string]*houjinbangou.Corporation{
			numA: {Name: "株式会社テスト", Kind: "301"},
			numB: {Name: "株式会社閉鎖", Kind: "301", CloseDate: "2024-03-31"},
			numC: {Name: "Foreign Inc.", Kind: "401"},
		},
		errFor: numD,
	}
	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindAllActive", 200, 0).Return(companies, nil)
	checked := mock.MatchedBy(func(p *time.Time) bool { return p != nil })
	repo.On("SaveRegistryCheck", mock.Anything, uint(1), numA, models.RegistryStatusVerified, "301", (*time.Time)(nil), checked).Return(true, nil).Once()
	closedOn := mock.MatchedBy(func(p *time.Time) bool { return p != nil && p.Format("2006-01-02") == "2024-03-31" })
	repo.On("SaveRegistryCheck", mock.Anything, uint(2), numB, models.RegistryStatusUnverified, "301", closedOn, checked).Return(true, nil).Once()
	repo.On("SaveRegistryCheck", mock.Anything, uint(3), numC, models.RegistryStatusForeign, "401", (*time.Time)(nil), checked).Return(true, nil).Once()
	repo.On("ResetRegistryStatus", mock.Anything, uint(6)).Return(nil).Once()

	cr := &fakeCrawlRepo{src: models.CrawlSource{ID: 9, TargetType: "verify_registry", ScheduleType: "daily", ScheduleTime: "04:30"}}
	svc := company.NewCrawlService(cr, repo, nil, nil)
	svc.SetRegistryFinder(finder)
	run, err := svc.RunSource(9)
	require.NoError(t, err)
	assert.Equal(t, "success", run.Status) // 1社の通信失敗は、バッチ全体の失敗にしない

	repo.AssertExpectations(t)
	// 通信に失敗した企業（ID 7）は状態を書かない（照合済みのまま）。ゲスト投稿・番号なしは問い合わせない
	for _, call := range repo.Calls {
		if call.Method == "SaveRegistryCheck" {
			assert.NotEqual(t, uint(7), call.Arguments.Get(1), "通信の失敗で状態を書いた")
		}
	}
	assert.ElementsMatch(t, []string{numD, numC, numB, numA}, finder.calls)
}

// 商号が一致しない（法人番号の誤りかもしれない）ときは、未照合にするだけで登記の事実は書かない。
func TestCrawlService_VerifyRegistry_NameMismatchWritesStatusOnly(t *testing.T) {
	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindAllActive", 200, 0).Return([]models.Company{{ID: 1, Name: "株式会社テスト", IsActive: true, CorporateNumber: numA}}, nil)
	repo.On("SaveRegistryCheck", mock.Anything, uint(1), numA, models.RegistryStatusUnverified, "", (*time.Time)(nil), (*time.Time)(nil)).Return(true, nil).Once()

	cr := &fakeCrawlRepo{src: models.CrawlSource{ID: 9, TargetType: "verify_registry"}}
	svc := company.NewCrawlService(cr, repo, nil, nil)
	svc.SetRegistryFinder(&fakeRegistryFinder{byNumber: map[string]*houjinbangou.Corporation{numA: {Name: "株式会社べつの会社", Kind: "301"}}})
	_, err := svc.RunSource(9)
	require.NoError(t, err)
	repo.AssertExpectations(t)
}

// 1回の上限で止め、続きの位置を残す。次の実行はその続きから照合する。
func TestCrawlService_VerifyRegistry_LimitAndCursor(t *testing.T) {
	t.Setenv("REGISTRY_VERIFY_DAILY_LIMIT", "1")
	companies := []models.Company{
		{ID: 2, Name: "株式会社テスト", IsActive: true, CorporateNumber: numA},
		{ID: 1, Name: "株式会社テスト", IsActive: true, CorporateNumber: numB},
	}
	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindAllActive", 200, 0).Return(companies, nil)
	repo.On("SaveRegistryCheck", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(true, nil)
	finder := &fakeRegistryFinder{byNumber: map[string]*houjinbangou.Corporation{
		numA: {Name: "株式会社テスト", Kind: "301"}, numB: {Name: "株式会社テスト", Kind: "301"},
	}}
	cr := &fakeCrawlRepo{src: models.CrawlSource{ID: 9, TargetType: "verify_registry"}}
	svc := company.NewCrawlService(cr, repo, nil, nil)
	svc.SetRegistryFinder(finder)

	_, err := svc.RunSource(9)
	require.NoError(t, err)
	assert.Equal(t, []string{numA}, finder.calls)
	assert.Equal(t, "2", cr.src.ProgressCursor)

	_, err = svc.RunSource(9)
	require.NoError(t, err)
	assert.Equal(t, []string{numA, numB}, finder.calls) // 続き（ID 1）から
	assert.Equal(t, "1", cr.src.ProgressCursor)

	_, err = svc.RunSource(9)
	require.NoError(t, err)
	assert.Equal(t, []string{numA, numB}, finder.calls) // 残りが無い
	assert.Equal(t, "", cr.src.ProgressCursor)          // 最後まで見たので、次回は先頭から
}

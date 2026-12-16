package company

import (
	"Backend/internal/config"
	"Backend/internal/models"
	"context"
	"testing"
	"time"
)

type warmRepoStub struct {
	rows  []models.CompanyL1WarmRow
	stats *models.L1CoverageStats
}

func (s *warmRepoStub) ListPublishedL1WarmCandidates(limit int, _ time.Duration) ([]models.CompanyL1WarmRow, error) {
	if limit < len(s.rows) {
		return s.rows[:limit], nil
	}
	return s.rows, nil
}

func (s *warmRepoStub) CountL1Coverage(_ time.Duration) (*models.L1CoverageStats, error) {
	return s.stats, nil
}

// 以下は CatalogWarmService が repository.CompanyRepository 全体を要求するため最小スタブ
func (s *warmRepoStub) FindAllActive(int, int) ([]models.Company, error) { return nil, nil }
func (s *warmRepoStub) FindAllActiveNames(string, int) ([]models.CompanyName, error) {
	return nil, nil
}
func (s *warmRepoStub) ListActiveFiltered(int, int, string, string, string, string, string, *uint) ([]models.Company, int64, error) {
	return nil, 0, nil
}
func (s *warmRepoStub) ListActiveIndustries() ([]string, error)               { return nil, nil }
func (s *warmRepoStub) FindAllPublished(int, int) ([]models.Company, error)   { return nil, nil }
func (s *warmRepoStub) CountPublished() (int64, error)                        { return 0, nil }
func (s *warmRepoStub) FindByID(uint) (*models.Company, error)                { return nil, nil }
func (s *warmRepoStub) FindByIDs([]uint) ([]models.Company, error)            { return nil, nil }
func (s *warmRepoStub) FindByName(string) (*models.Company, error)            { return nil, nil }
func (s *warmRepoStub) FindByCorporateNumber(string) (*models.Company, error) { return nil, nil }
func (s *warmRepoStub) GetWeightProfile(uint, *uint) (*models.CompanyWeightProfile, error) {
	return nil, nil
}
func (s *warmRepoStub) GetWeightProfilesByCompanyIDs([]uint) (map[uint]*models.CompanyWeightProfile, error) {
	return map[uint]*models.CompanyWeightProfile{}, nil
}
func (s *warmRepoStub) Create(*models.Company) error { return nil }
func (s *warmRepoStub) Update(*models.Company) error { return nil }
func (s *warmRepoStub) SaveFetchedInfo(context.Context, *models.Company, []string) error {
	return nil
}
func (s *warmRepoStub) FindJobPositionByCompanyAndTitle(uint, string) (*models.CompanyJobPosition, error) {
	return nil, nil
}
func (s *warmRepoStub) FindJobPositionByID(uint) (*models.CompanyJobPosition, error) { return nil, nil }
func (s *warmRepoStub) CreateJobPosition(*models.CompanyJobPosition) error           { return nil }
func (s *warmRepoStub) UpdateJobPosition(*models.CompanyJobPosition) error           { return nil }
func (s *warmRepoStub) FindJobPositionsByCompany(uint) ([]models.CompanyJobPosition, error) {
	return nil, nil
}
func (s *warmRepoStub) ListJobPositions(*uint, *uint, int) ([]models.CompanyJobPosition, error) {
	return nil, nil
}
func (s *warmRepoStub) ListJobPositionsPage(context.Context, *uint, *uint, int, int) ([]models.CompanyJobPosition, error) {
	return nil, nil
}
func (s *warmRepoStub) CreateOrUpdateWeightProfile(*models.CompanyWeightProfile) error { return nil }
func (s *warmRepoStub) CountWeightProfiles() (int64, error)                            { return 0, nil }
func (s *warmRepoStub) CountPublishedWithoutWeightProfile() (int64, error)             { return 0, nil }
func (s *warmRepoStub) ListActiveMissingFetchCandidates(int, bool) ([]models.Company, error) {
	return nil, nil
}

func TestL1WarmPriority_SIFirst(t *testing.T) {
	if got := L1WarmPriority("株式会社テスト", "情報サービス・SI"); got != 0 {
		t.Fatalf("SI industry priority=%d want 0", got)
	}
	if got := L1WarmPriority("飲食店ABC", "外食"); got != 1 {
		t.Fatalf("non-IT priority=%d want 1", got)
	}
}

func TestWarmL1_DryRunOrdersSIFirst(t *testing.T) {
	repo := &warmRepoStub{
		rows: []models.CompanyL1WarmRow{
			{Company: models.Company{ID: 1, Name: "飲食A", Industry: "外食"}, HasWeightProfile: false},
			{Company: models.Company{ID: 2, Name: "中小SI株式会社", Industry: "システム開発"}, HasWeightProfile: false},
			{Company: models.Company{ID: 3, Name: "メーカーB", Industry: "製造"}, HasWeightProfile: false},
		},
		stats: &models.L1CoverageStats{PublishedTotal: 3, NeedsWarm: 3},
	}
	svc := NewCatalogWarmService(repo, nil, nil)
	res, err := svc.WarmL1(context.Background(), L1WarmOptions{
		Limit: 2, DryRun: true, IncludeInfo: true, IncludePersona: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.CandidateN != 2 {
		t.Fatalf("candidate_count=%d want 2", res.CandidateN)
	}
	if res.Items[0].CompanyID != 2 {
		t.Fatalf("first=%d want SI company 2", res.Items[0].CompanyID)
	}
}

// #warm-l1-parallel: WarmL1が並列(errgroup)で全候補を処理し、concurrencyを
// レスポンスへ反映すること。fetcherがnilのケースで並列処理そのもの(集計・
// mutex排他)を検証する(company_missing_batch_service_testと同じ手法)。
func TestWarmL1_RunsInParallelWithNilFetchers(t *testing.T) {
	rows := make([]models.CompanyL1WarmRow, 8)
	for i := range rows {
		rows[i] = models.CompanyL1WarmRow{
			Company:          models.Company{ID: uint(i + 1), Name: "社", Industry: "製造"},
			HasWeightProfile: false,
		}
	}
	repo := &warmRepoStub{
		rows:  rows,
		stats: &models.L1CoverageStats{PublishedTotal: 8, NeedsWarm: 8},
	}
	svc := NewCatalogWarmService(repo, nil, nil)

	result, err := svc.WarmL1(context.Background(), L1WarmOptions{
		Limit:          8,
		IncludeInfo:    true,
		IncludePersona: true,
		Concurrency:    4,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Concurrency != 4 {
		t.Fatalf("concurrency=%d want 4", result.Concurrency)
	}
	if result.Processed != 8 {
		t.Fatalf("processed=%d want 8", result.Processed)
	}
	// info/persona 双方 skipped_no_fetcher = 1社あたり2件
	if result.Skipped != 16 {
		t.Fatalf("skipped=%d want 16 (nil fetchers)", result.Skipped)
	}
	for _, item := range result.Items {
		if item.InfoStatus != "skipped_no_fetcher" || item.PersonaStatus != "skipped_no_fetcher" {
			t.Fatalf("company=%d info=%q persona=%q", item.CompanyID, item.InfoStatus, item.PersonaStatus)
		}
	}
}

func TestL1WarmDefaultConcurrency(t *testing.T) {
	if defaultL1WarmConcurrency != 8 {
		t.Fatalf("default concurrency=%d want 8", defaultL1WarmConcurrency)
	}
	svc := NewCatalogWarmService(&warmRepoStub{
		stats: &models.L1CoverageStats{},
	}, nil, nil)
	result, err := svc.WarmL1(context.Background(), L1WarmOptions{DryRun: true, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if result.Concurrency != defaultL1WarmConcurrency {
		t.Fatalf("concurrency=%d want %d", result.Concurrency, defaultL1WarmConcurrency)
	}
}

func TestClampL1WarmConcurrency(t *testing.T) {
	tests := []struct {
		name string
		in   int
		want int
	}{
		{"未指定はデフォルト", 0, defaultL1WarmConcurrency},
		{"範囲内はそのまま", 3, 3},
		{"上限でクランプ", 100, config.MissingBatchMaxConcurrency()},
		{"負数はデフォルト", -1, defaultL1WarmConcurrency},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := clampL1WarmConcurrency(tt.in); got != tt.want {
				t.Fatalf("%d -> %d want %d", tt.in, got, tt.want)
			}
		})
	}
}

func TestCoverage_Rates(t *testing.T) {
	repo := &warmRepoStub{
		stats: &models.L1CoverageStats{
			PublishedTotal: 100,
			InfoFresh:      80,
			HasProfile:     50,
			NeedsWarm:      40,
		},
	}
	svc := NewCatalogWarmService(repo, nil, nil)
	cov, err := svc.Coverage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cov.InfoRate != 0.8 {
		t.Fatalf("info_rate=%v want 0.8", cov.InfoRate)
	}
	if cov.ProfileRate != 0.5 {
		t.Fatalf("profile_rate=%v want 0.5", cov.ProfileRate)
	}
	if !cov.BelowTarget {
		t.Fatal("expected below_target")
	}
	if len(cov.Alerts) == 0 {
		t.Fatal("expected alerts")
	}
	// #1380: プロファイルが無い企業はマッチング対象外。
	// 一部欠損（ここでは 100社中50社）でも運用者が件数を直接読めること。
	if cov.MissingProfile != 50 {
		t.Fatalf("companies_without_profile=%d want 50", cov.MissingProfile)
	}
}

// TestCoverage_MissingProfileNeverNegative は集計タイミングのズレで
// HasProfile > PublishedTotal になっても負の件数を出さないことを固定する。
func TestCoverage_MissingProfileNeverNegative(t *testing.T) {
	repo := &warmRepoStub{
		stats: &models.L1CoverageStats{PublishedTotal: 10, HasProfile: 12},
	}
	cov, err := NewCatalogWarmService(repo, nil, nil).Coverage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cov.MissingProfile != 0 {
		t.Fatalf("companies_without_profile=%d want 0", cov.MissingProfile)
	}
}

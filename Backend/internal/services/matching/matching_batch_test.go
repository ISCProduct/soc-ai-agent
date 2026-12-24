package matching

import (
	"Backend/internal/models"
	"context"
	"errors"
	"testing"
	"time"
)

// matchingCompanyRepo は CalculateMatching 用の最小スタブ。
type matchingCompanyRepo struct {
	companies           []models.Company
	profiles            map[uint]*models.CompanyWeightProfile
	findPublishedCalls  int
	findPublishedErr    error
	countPublishedErr   error
	findPublishedOffset []int
}

func (s *matchingCompanyRepo) FindAllPublished(limit, offset int) ([]models.Company, error) {
	s.findPublishedCalls++
	s.findPublishedOffset = append(s.findPublishedOffset, offset)
	if s.findPublishedErr != nil {
		return nil, s.findPublishedErr
	}
	if offset < 0 {
		offset = 0
	}
	if offset >= len(s.companies) {
		return nil, nil
	}
	end := len(s.companies)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	return s.companies[offset:end], nil
}
func (s *matchingCompanyRepo) GetWeightProfilesByCompanyIDs([]uint) (map[uint]*models.CompanyWeightProfile, error) {
	return s.profiles, nil
}
func (s *matchingCompanyRepo) FindAllActive(int, int) ([]models.Company, error) { return nil, nil }
func (s *matchingCompanyRepo) FindAllActiveNames(string, int) ([]models.CompanyName, error) {
	return nil, nil
}
func (s *matchingCompanyRepo) ListActiveFiltered(int, int, string, string, string, string, string, *uint) ([]models.Company, int64, error) {
	return nil, 0, nil
}
func (s *matchingCompanyRepo) ListActiveIndustries() ([]string, error) { return nil, nil }
func (s *matchingCompanyRepo) CountPublished() (int64, error) {
	if s.countPublishedErr != nil {
		return 0, s.countPublishedErr
	}
	return int64(len(s.companies)), nil
}
func (s *matchingCompanyRepo) FindByID(uint) (*models.Company, error) { return nil, nil }
func (s *matchingCompanyRepo) FindByIDs([]uint) ([]models.Company, error) {
	return nil, nil
}
func (s *matchingCompanyRepo) FindByName(string) (*models.Company, error)            { return nil, nil }
func (s *matchingCompanyRepo) FindByCorporateNumber(string) (*models.Company, error) { return nil, nil }
func (s *matchingCompanyRepo) GetWeightProfile(uint, *uint) (*models.CompanyWeightProfile, error) {
	return nil, nil
}
func (s *matchingCompanyRepo) Create(*models.Company) error { return nil }
func (s *matchingCompanyRepo) Update(*models.Company) error { return nil }
func (s *matchingCompanyRepo) SaveFetchedInfo(context.Context, *models.Company, []string) error {
	return nil
}
func (s *matchingCompanyRepo) FindJobPositionByCompanyAndTitle(uint, string) (*models.CompanyJobPosition, error) {
	return nil, nil
}
func (s *matchingCompanyRepo) FindJobPositionByID(uint) (*models.CompanyJobPosition, error) {
	return nil, nil
}
func (s *matchingCompanyRepo) CreateJobPosition(*models.CompanyJobPosition) error { return nil }
func (s *matchingCompanyRepo) UpdateJobPosition(*models.CompanyJobPosition) error { return nil }
func (s *matchingCompanyRepo) FindJobPositionsByCompany(uint) ([]models.CompanyJobPosition, error) {
	return nil, nil
}
func (s *matchingCompanyRepo) ListJobPositions(*uint, *uint, int) ([]models.CompanyJobPosition, error) {
	return nil, nil
}
func (s *matchingCompanyRepo) ListJobPositionsPage(context.Context, *uint, *uint, int, int) ([]models.CompanyJobPosition, error) {
	return nil, nil
}
func (s *matchingCompanyRepo) CreateOrUpdateWeightProfile(*models.CompanyWeightProfile) error {
	return nil
}
func (s *matchingCompanyRepo) CountWeightProfiles() (int64, error) {
	return int64(len(s.profiles)), nil
}
func (s *matchingCompanyRepo) CountPublishedWithoutWeightProfile() (int64, error) {
	var n int64
	for i := range s.companies {
		if s.profiles[s.companies[i].ID] == nil {
			n++
		}
	}
	return n, nil
}
func (s *matchingCompanyRepo) ListPublishedL1WarmCandidates(int, time.Duration) ([]models.CompanyL1WarmRow, error) {
	return nil, nil
}
func (s *matchingCompanyRepo) CountL1Coverage(time.Duration) (*models.L1CoverageStats, error) {
	return nil, nil
}
func (s *matchingCompanyRepo) ListActiveMissingFetchCandidates(int, bool) ([]models.Company, error) {
	return nil, nil
}

type matchingScoreRepo struct {
	scores []models.UserWeightScore
}

func (s *matchingScoreRepo) SetScore(uint, string, string, float64) error { return nil }
func (s *matchingScoreRepo) AddScore(uint, string, string, float64) error { return nil }
func (s *matchingScoreRepo) SetScoreWithPromptVersion(uint, string, string, float64, string) error {
	return nil
}
func (s *matchingScoreRepo) AddScoreWithPromptVersion(uint, string, string, float64, string) error {
	return nil
}
func (s *matchingScoreRepo) FindByUserAndSession(uint, string) ([]models.UserWeightScore, error) {
	return s.scores, nil
}
func (s *matchingScoreRepo) FindTopCategories(uint, string, int) ([]models.UserWeightScore, error) {
	return nil, nil
}
func (s *matchingScoreRepo) FindByUserSessionAndCategory(uint, string, string) (*models.UserWeightScore, error) {
	return nil, nil
}
func (s *matchingScoreRepo) CountByUserAndSession(uint, string) (int64, error) {
	return int64(len(s.scores)), nil
}

type matchingMatchRepo struct {
	batchCalls int
	saved      int
	// savedMatches は保存対象そのもの。どの企業が対象に残ったかを検証する（#1380）
	savedMatches []*models.UserCompanyMatch
}

func (s *matchingMatchRepo) CreateOrUpdate(*models.UserCompanyMatch) error { return nil }
func (s *matchingMatchRepo) CreateOrUpdateBatch(_ uint, _ string, matches []*models.UserCompanyMatch) (int, error) {
	s.batchCalls++
	s.saved = len(matches)
	s.savedMatches = matches
	return len(matches), nil
}
func (s *matchingMatchRepo) FindTopMatchesByUserAndSession(uint, string, int) ([]*models.UserCompanyMatch, error) {
	return nil, nil
}
func (s *matchingMatchRepo) FindFavoritedByUser(context.Context, uint) ([]*models.UserCompanyMatch, error) {
	return nil, nil
}
func (s *matchingMatchRepo) FindByID(uint) (*models.UserCompanyMatch, error)     { return nil, nil }
func (s *matchingMatchRepo) MarkAsViewed(uint) error                             { return nil }
func (s *matchingMatchRepo) ToggleFavorite(uint) error                           { return nil }
func (s *matchingMatchRepo) SetFavorite(context.Context, uint, bool) error       { return nil }
func (s *matchingMatchRepo) UnfavoriteCompany(context.Context, uint, uint) error { return nil }
func (s *matchingMatchRepo) MarkAsApplied(uint) error                            { return nil }
func (s *matchingMatchRepo) GetMatchStatistics(uint, string) (map[string]any, error) {
	return nil, nil
}

func TestCalculateMatching_UsesBatchProfileAndUpsert(t *testing.T) {
	companyRepo := &matchingCompanyRepo{
		companies: []models.Company{
			{ID: 1, Name: "A社", Industry: "IT"},
			{ID: 2, Name: "B社", Industry: "製造"},
			{ID: 3, Name: "C社", Industry: "IT"}, // プロファイルなし → 対象外(#1380)
		},
		profiles: map[uint]*models.CompanyWeightProfile{
			1: {CompanyID: 1, TechnicalOrientation: 80},
			2: {CompanyID: 2, TechnicalOrientation: 40},
		},
	}
	scoreRepo := &matchingScoreRepo{
		scores: []models.UserWeightScore{
			{WeightCategory: "技術志向", Score: 70},
		},
	}
	matchRepo := &matchingMatchRepo{}

	svc := NewMatchingService(scoreRepo, companyRepo, matchRepo, nil)
	if err := svc.CalculateMatching(context.Background(), 10, "sess-1"); err != nil {
		t.Fatalf("CalculateMatching: %v", err)
	}
	if matchRepo.batchCalls != 1 {
		t.Fatalf("CreateOrUpdateBatch calls=%d want 1", matchRepo.batchCalls)
	}
	if matchRepo.saved != 2 {
		t.Fatalf("saved matches=%d want 2 (プロファイル無しは対象外)", matchRepo.saved)
	}
}

func publishedCompanies(n int) []models.Company {
	cs := make([]models.Company, n)
	for i := range cs {
		cs[i] = models.Company{ID: uint(i + 1)}
	}
	return cs
}

func TestLoadAllPublishedCompanies_PaginatesBeyondPageSize(t *testing.T) {
	repo := &matchingCompanyRepo{companies: publishedCompanies(matchingPublishedPageSize + 1)}
	svc := NewMatchingService(nil, repo, nil, nil)
	got, err := svc.loadAllPublishedCompanies()
	if err != nil {
		t.Fatalf("loadAllPublishedCompanies: %v", err)
	}
	if len(got) != matchingPublishedPageSize+1 {
		t.Fatalf("got %d companies, want %d", len(got), matchingPublishedPageSize+1)
	}
	if repo.findPublishedCalls != 2 {
		t.Fatalf("FindAllPublished calls=%d want 2", repo.findPublishedCalls)
	}
	if len(repo.findPublishedOffset) != 2 || repo.findPublishedOffset[0] != 0 || repo.findPublishedOffset[1] != matchingPublishedPageSize {
		t.Fatalf("offsets=%v want [0 %d]", repo.findPublishedOffset, matchingPublishedPageSize)
	}
}

func TestLoadAllPublishedCompanies_ExactPageSizeDoesNotFetchNext(t *testing.T) {
	repo := &matchingCompanyRepo{companies: publishedCompanies(matchingPublishedPageSize)}
	svc := NewMatchingService(nil, repo, nil, nil)
	got, err := svc.loadAllPublishedCompanies()
	if err != nil {
		t.Fatalf("loadAllPublishedCompanies: %v", err)
	}
	if len(got) != matchingPublishedPageSize {
		t.Fatalf("got %d companies, want %d", len(got), matchingPublishedPageSize)
	}
	if repo.findPublishedCalls != 1 {
		t.Fatalf("FindAllPublished calls=%d want 1 (no empty second page)", repo.findPublishedCalls)
	}
}

func TestLoadAllPublishedCompanies_Empty(t *testing.T) {
	repo := &matchingCompanyRepo{}
	svc := NewMatchingService(nil, repo, nil, nil)
	got, err := svc.loadAllPublishedCompanies()
	if err != nil {
		t.Fatalf("loadAllPublishedCompanies: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %d companies, want 0", len(got))
	}
	if repo.findPublishedCalls != 0 {
		t.Fatalf("FindAllPublished calls=%d want 0", repo.findPublishedCalls)
	}
}

func TestLoadAllPublishedCompanies_FetchErrorDropsPartial(t *testing.T) {
	repo := &matchingCompanyRepo{
		companies:        publishedCompanies(matchingPublishedPageSize + 1),
		findPublishedErr: errors.New("db down"),
	}
	svc := NewMatchingService(nil, repo, nil, nil)
	got, err := svc.loadAllPublishedCompanies()
	if err == nil {
		t.Fatal("expected error")
	}
	if got != nil {
		t.Fatalf("partial result leaked: %d companies", len(got))
	}
}

func (s *matchingMatchRepo) FindTopMatchesByScore(_ context.Context, userID uint, sessionID string, limit int) ([]*models.UserCompanyMatch, error) {
	return s.FindTopMatchesByUserAndSession(userID, sessionID, limit)
}

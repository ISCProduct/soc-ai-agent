package analysis_test

import (
	"context"
	"testing"

	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/services/analysis"
)

// orderStubMatchRepo は、希望の段の並び（推薦一覧）と段なしの並びで別の企業を返す。
type orderStubMatchRepo struct {
	repository.UserCompanyMatchRepository
}

func (orderStubMatchRepo) FindTopMatchesByScore(context.Context, uint, string, int) ([]*models.UserCompanyMatch, error) {
	return []*models.UserCompanyMatch{{CompanyID: 111, MatchScore: 80, Company: models.Company{ID: 111, Name: "段なしの上位"}}}, nil
}

func (orderStubMatchRepo) FindTopMatchesByUserAndSession(uint, string, int) ([]*models.UserCompanyMatch, error) {
	return []*models.UserCompanyMatch{{CompanyID: 222, MatchScore: 60, Company: models.Company{ID: 222, Name: "段の上位"}}}, nil
}

func (orderStubMatchRepo) GetMatchStatistics(uint, string) (map[string]any, error) {
	return map[string]any{}, nil
}

// 分析の推薦は、希望の段を入れない志向の近さの順（FindTopMatchesByScore）で上位を読む（SOCAIAGENT-850）。
func TestBuildAnalysisSummary_RecommendationsUseMatchesByScore(t *testing.T) {
	svc := analysis.NewAnalysisScoringService(&mockUserWeightScoreRepo{}, &mockChatMessageRepo{}, nil, &mockConversationContextRepo{}, nil, nil, orderStubMatchRepo{}, nil, nil)
	got, err := svc.BuildAnalysisSummary(context.Background(), 1, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if c := got.Recommendations.TopCompanies; len(c) != 1 || c[0].ID != 111 {
		t.Fatalf("段なしの並びで読むはず: %+v", c)
	}
}

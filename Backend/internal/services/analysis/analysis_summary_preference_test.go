package analysis_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/services/analysis"
)

// prefChatRepo は、希望（分野・勤務地）の質問と答えを含む会話を返す。
type prefChatRepo struct{ mockChatMessageRepo }

func (prefChatRepo) FindRecentBySessionIDForUser(string, uint, int) ([]models.ChatMessage, error) {
	return []models.ChatMessage{
		{Role: "assistant", Content: "働きたい地域の希望はありますか？\n\n1. 東京都"},
		{Role: "user", Content: "神奈川で働きたいです"},
		{Role: "assistant", Content: "チームで取り組んだことを教えてください。"},
		{Role: "user", Content: "新しい技術に挑戦したいです。"},
	}, nil
}

// 分析要約の LLM 入力に、希望への答えを入れない（SOCAIAGENT-850）。
func TestBuildAnalysisSummary_ExcludesPreferenceAnswers(t *testing.T) {
	_, aiClient, bodies := newOpenAITestServerForAnalysis(t, `{"strengths":[],"concerns":[],"recommended_working_style":""}`)
	svc := analysis.NewAnalysisScoringService(&mockUserWeightScoreRepo{}, &prefChatRepo{}, nil, &mockConversationContextRepo{}, nil, nil, nil, aiClient, nil)
	if _, err := svc.BuildAnalysisSummary(context.Background(), 1, "s1"); err != nil {
		t.Fatal(err)
	}
	var body string
	select {
	case b := <-bodies:
		body = string(b)
	case <-time.After(5 * time.Second):
		t.Fatal("リクエストが送られなかった")
	}
	if strings.Contains(body, "神奈川で働きたいです") {
		t.Fatalf("希望への答えが入っている: %s", body)
	}
	if !strings.Contains(body, "新しい技術に挑戦したいです。") {
		t.Fatalf("診断の答えが消えた: %s", body)
	}
}

// windowChatRepo は、会話全体から直近 limit 件を返す（本番の FindRecentBySessionIDForUser と同じ切り方）。
type windowChatRepo struct {
	mockChatMessageRepo
	all []models.ChatMessage
}

func (r *windowChatRepo) FindRecentBySessionIDForUser(_ string, _ uint, limit int) ([]models.ChatMessage, error) {
	if len(r.all) > limit {
		return r.all[len(r.all)-limit:], nil
	}
	return r.all, nil
}

// 直近30件の先頭が希望への答えでも（質問は窓の外）、要約の LLM 入力に入れない（SOCAIAGENT-850）。
func TestBuildAnalysisSummary_ExcludesPreferenceAnswerAtWindowStart(t *testing.T) {
	all := []models.ChatMessage{
		{Role: "assistant", Content: "働きたい地域の希望はありますか？\n\n1. 東京都"},
		{Role: "user", Content: "神奈川で働きたいです"},
	}
	for range 14 {
		all = append(all, models.ChatMessage{Role: "assistant", Content: "チームで取り組んだことを教えてください。"},
			models.ChatMessage{Role: "user", Content: "新しい技術に挑戦したいです。"})
	}
	all = append(all, models.ChatMessage{Role: "assistant", Content: "最後の質問です。"}) // 直近30件の先頭が希望への答えになる
	_, aiClient, bodies := newOpenAITestServerForAnalysis(t, `{"strengths":[],"concerns":[],"recommended_working_style":""}`)
	svc := analysis.NewAnalysisScoringService(&mockUserWeightScoreRepo{}, &windowChatRepo{all: all}, nil, &mockConversationContextRepo{}, nil, nil, nil, aiClient, nil)
	if _, err := svc.BuildAnalysisSummary(context.Background(), 1, "s1"); err != nil {
		t.Fatal(err)
	}
	select {
	case b := <-bodies:
		if strings.Contains(string(b), "神奈川で働きたいです") {
			t.Fatalf("希望への答えが入っている: %s", b)
		}
		if !strings.Contains(string(b), "新しい技術に挑戦したいです。") {
			t.Fatalf("診断の答えが消えた: %s", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("リクエストが送られなかった")
	}
}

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

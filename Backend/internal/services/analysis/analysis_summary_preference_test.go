package analysis_test

import (
	"context"
	"strings"
	"testing"
	"time"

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

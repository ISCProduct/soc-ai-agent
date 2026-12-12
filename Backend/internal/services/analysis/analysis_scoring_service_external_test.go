package analysis_test

// 分析スコアリングサービスのユニットテスト
// 実行: cd Backend && go test ./internal/services/... -run TestRuleBased -v

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"Backend/internal/models"
	openaiPkg "Backend/internal/openai"
	"Backend/internal/services/analysis"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
)

// newOpenAITestServer は簡易な OpenAI テストサーバーを起動して指定の応答を返します。
func newOpenAITestServerForAnalysis(t *testing.T, responseBody string) (*httptest.Server, *openaiPkg.Client, <-chan []byte) {
	t.Helper()
	requestBodies := make(chan []byte, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "failed to read request", http.StatusBadRequest)
			return
		}
		requestBodies <- body

		w.Header().Set("Content-Type", "application/json")
		resp := openai.ChatCompletionResponse{
			ID:    "test-id",
			Model: "gpt-4o",
			Choices: []openai.ChatCompletionChoice{
				{
					Message: openai.ChatCompletionMessage{
						Role:    "assistant",
						Content: responseBody,
					},
					FinishReason: "stop",
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(srv.Close)
	return srv, openaiPkg.NewWithBaseURL(srv.URL, "gpt-4o"), requestBodies
}

// mock implementations
type mockChatMessageRepo struct{}

func (m *mockChatMessageRepo) Create(msg *models.ChatMessage) error { return nil }
func (m *mockChatMessageRepo) FindByUserID(userID uint) ([]models.ChatMessage, error) {
	return nil, nil
}
func (m *mockChatMessageRepo) FindBySessionIDForUser(sessionID string, userID uint) ([]models.ChatMessage, error) {
	return nil, nil
}

func (m *mockChatMessageRepo) FindRecentBySessionIDForUser(
	sessionID string, userID uint, limit int,
) ([]models.ChatMessage, error) {
	return []models.ChatMessage{
		{Role: "user", Content: "私はバックエンド開発が好きで、チームでの協調を重視します。"},
		{Role: "user", Content: "新しい技術に挑戦したいです。"},
	}, nil
}

func (m *mockChatMessageRepo) ExistsBySessionIDForOtherUser(sessionID string, userID uint) (bool, error) {
	return false, nil
}
func (m *mockChatMessageRepo) GetUserSessions(userID uint) ([]models.ChatSession, error) {
	return nil, nil
}

type mockConversationContextRepo struct {
	saved string
}

func (m *mockConversationContextRepo) GetBySessionID(sessionID string) (*models.ConversationContext, error) {
	return &models.ConversationContext{SessionID: sessionID}, nil
}
func (m *mockConversationContextRepo) GetOrCreate(userID uint, sessionID string) (*models.ConversationContext, error) {
	return &models.ConversationContext{UserID: userID, SessionID: sessionID}, nil
}
func (m *mockConversationContextRepo) SetJobCategoryID(userID uint, sessionID string, jobCategoryID uint) error {
	return nil
}
func (m *mockConversationContextRepo) GetJobCategoryID(sessionID string) (uint, error) { return 0, nil }
func (m *mockConversationContextRepo) SetDesiredLocation(context.Context, uint, string, string) error {
	return nil
}
func (m *mockConversationContextRepo) GetDesiredLocation(context.Context, string) (string, error) {
	return "", nil
}
func (m *mockConversationContextRepo) SetIndustryIDs(context.Context, uint, string, []uint) error {
	return nil
}
func (m *mockConversationContextRepo) CapturePreferenceHints(context.Context, uint, string, string, uint) error {
	return nil
}
func (m *mockConversationContextRepo) SetSessionSummary(userID uint, sessionID string, summary string) error {
	m.saved = summary
	return nil
}
func (m *mockConversationContextRepo) SetConsultIntent(userID uint, sessionID string, intent string) error {
	return nil
}
func (m *mockConversationContextRepo) GetConsultIntent(sessionID string) (string, error) {
	return "", nil
}

type mockUserWeightScoreRepo struct{}

func (m *mockUserWeightScoreRepo) SetScore(userID uint, sessionID, category string, absoluteScore float64) error {
	return nil
}
func (m *mockUserWeightScoreRepo) SetScoreWithPromptVersion(userID uint, sessionID, category string, absoluteScore float64, promptVersion string) error {
	return nil
}
func (m *mockUserWeightScoreRepo) AddScore(userID uint, sessionID, category string, delta float64) error {
	return nil
}
func (m *mockUserWeightScoreRepo) AddScoreWithPromptVersion(userID uint, sessionID, category string, delta float64, promptVersion string) error {
	return nil
}
func (m *mockUserWeightScoreRepo) FindByUserAndSession(userID uint, sessionID string) ([]models.UserWeightScore, error) {
	return []models.UserWeightScore{
		{UserID: userID, SessionID: sessionID, WeightCategory: "技術志向", Score: 80},
		{UserID: userID, SessionID: sessionID, WeightCategory: "チームワーク志向", Score: 75},
	}, nil
}
func (m *mockUserWeightScoreRepo) FindTopCategories(userID uint, sessionID string, limit int) ([]models.UserWeightScore, error) {
	scores, err := m.FindByUserAndSession(userID, sessionID)
	if err != nil || len(scores) <= limit {
		return scores, err
	}
	return scores[:limit], nil
}
func (m *mockUserWeightScoreRepo) FindByUserSessionAndCategory(userID uint, sessionID, category string) (*models.UserWeightScore, error) {
	return &models.UserWeightScore{UserID: userID, SessionID: sessionID, WeightCategory: category, Score: 80}, nil
}
func (m *mockUserWeightScoreRepo) CountByUserAndSession(userID uint, sessionID string) (int64, error) {
	return 2, nil
}

func TestBuildAnalysisSummary_WithLLM(t *testing.T) {
	// モック OpenAI サーバー: 構造化JSONを返す
	responseBody := `{"strengths": ["技術志向"], "concerns": ["面接準備不足"], "recommended_working_style": "チームで協調しつつ個人で裁量を持つ"}`
	srv, aiClient, requestBodies := newOpenAITestServerForAnalysis(t, responseBody)
	_ = srv

	chatRepo := &mockChatMessageRepo{}
	convRepo := &mockConversationContextRepo{}
	scoreRepo := &mockUserWeightScoreRepo{}

	svc := analysis.NewAnalysisScoringService(scoreRepo, chatRepo, nil, convRepo, nil, nil, nil, aiClient, nil)

	summary, err := svc.BuildAnalysisSummary(context.Background(), 1, "session-123")
	assert.NoError(t, err)
	assert.NotNil(t, summary)
	assert.Equal(t, responseBody, summary.LLMRawSummary)
	assert.NotNil(t, summary.LLMStructured)
	assert.Contains(t, summary.LLMStructured.Strengths, "技術志向")
	// 永続化が呼ばれていること
	assert.Equal(t, responseBody, convRepo.saved)

	var requestBody []byte
	select {
	case requestBody = <-requestBodies:
	case <-time.After(5 * time.Second):
		t.Fatal("OpenAI API にリクエストが送信されなかった")
	}

	var request struct {
		ResponseFormat struct {
			Type       string `json:"type"`
			JSONSchema struct {
				Name   string          `json:"name"`
				Strict bool            `json:"strict"`
				Schema json.RawMessage `json:"schema"`
			} `json:"json_schema"`
		} `json:"response_format"`
	}
	assert.NoError(t, json.Unmarshal(requestBody, &request))
	assert.Equal(t, "json_schema", request.ResponseFormat.Type)
	assert.Equal(t, "analysis_summary", request.ResponseFormat.JSONSchema.Name)
	assert.True(t, request.ResponseFormat.JSONSchema.Strict)

	var schema struct {
		AdditionalProperties bool                       `json:"additionalProperties"`
		Required             []string                   `json:"required"`
		Properties           map[string]json.RawMessage `json:"properties"`
	}
	assert.NoError(t, json.Unmarshal(request.ResponseFormat.JSONSchema.Schema, &schema))
	assert.False(t, schema.AdditionalProperties)
	assert.ElementsMatch(t, []string{"strengths", "concerns", "recommended_working_style"}, schema.Required)
	assert.Len(t, schema.Properties, 3)
}

func TestRuleBasedFutureAnalyzerScore(t *testing.T) {
	analyzer := analysis.NewRuleBasedFutureAnalyzer()

	tests := []struct {
		name         string
		messages     []models.ChatMessage
		wantScore    float64
		wantKeywords []string
	}{
		{
			name:      "空メッセージは0点",
			messages:  nil,
			wantScore: 0,
		},
		{
			name: "user以外は無視",
			messages: []models.ChatMessage{
				{Role: "assistant", Content: "成長したいですか"},
			},
			wantScore: 0,
		},
		{
			name: "キーワードを重複なく検出してスコア化",
			messages: []models.ChatMessage{
				{Role: "user", Content: "将来は成長して、海外にも挑戦したいです"},
				{Role: "user", Content: "さらに成長したい"},
			},
			wantScore:    0.8, // 4 / threshold(5)
			wantKeywords: []string{"将来", "成長", "海外", "挑戦"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotScore, gotKeywords := analyzer.Score(tt.messages)
			if math.Abs(gotScore-tt.wantScore) > 1e-9 {
				t.Fatalf("score mismatch: got=%v want=%v", gotScore, tt.wantScore)
			}
			for _, keyword := range tt.wantKeywords {
				if !slices.Contains(gotKeywords, keyword) {
					t.Fatalf("expected keyword %q in %v", keyword, gotKeywords)
				}
			}
		})
	}
}

func TestBuildScoreComment(t *testing.T) {
	tests := []struct {
		name     string
		scores   analysis.AnalysisScores
		contains []string
	}{
		{
			name:   "未評価コメント",
			scores: analysis.AnalysisScores{},
			contains: []string{
				"チャット診断を完了させることで",
			},
		},
		{
			name: "高評価コメント",
			scores: analysis.AnalysisScores{
				JobScore:      0.85,
				InterestScore: 0.82,
				AptitudeScore: 0.81,
				FutureScore:   0.80,
				FinalScore:    0.83,
			},
			contains: []string{
				"志望職種への適性が高い",
				"企業への関心・意欲が非常に高い",
				"総合的に非常に優れたプロフィールです",
			},
		},
		{
			name: "中位評価コメント",
			scores: analysis.AnalysisScores{
				JobScore:      0.55,
				InterestScore: 0.52,
				AptitudeScore: 0.51,
				FutureScore:   0.50,
				FinalScore:    0.61,
			},
			contains: []string{
				"一定水準ある",
				"示されている",
				"総合的にバランスの取れたプロフィールです",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := analysis.BuildScoreComment(tt.scores)
			for _, part := range tt.contains {
				if !strings.Contains(got, part) {
					t.Fatalf("expected %q in %q", part, got)
				}
			}
		})
	}
}

func TestBuildJobSuitabilityComment(t *testing.T) {
	tests := []struct {
		name               string
		scores             []models.UserWeightScore
		wantCommentContain string
		wantMinRoles       int
		wantRoleContain    string
	}{
		{
			name:         "空スコア",
			scores:       nil,
			wantMinRoles: 0,
		},
		{
			name: "主要スコアがある場合にコメントとロールを返す",
			scores: []models.UserWeightScore{
				{WeightCategory: "リーダーシップ志向", Score: 90},
				{WeightCategory: "成長志向", Score: 85},
				{WeightCategory: "チャレンジ志向", Score: 80},
				{WeightCategory: "技術志向", Score: 78},
			},
			wantCommentContain: "強みがあります",
			wantMinRoles:       1,
			wantRoleContain:    "プロジェクトマネージャー",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			comment, roles := analysis.BuildJobSuitabilityComment(tt.scores)
			if tt.wantCommentContain != "" && !strings.Contains(comment, tt.wantCommentContain) {
				t.Fatalf("expected comment to contain %q, got %q", tt.wantCommentContain, comment)
			}
			if len(roles) < tt.wantMinRoles {
				t.Fatalf("roles length mismatch: got=%d want>=%d", len(roles), tt.wantMinRoles)
			}
			if tt.wantRoleContain != "" {
				found := false
				for _, role := range roles {
					if strings.Contains(role.Title, tt.wantRoleContain) {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("expected a role title containing %q, got=%v", tt.wantRoleContain, roles)
				}
			}
		})
	}
}

func TestParseEmbedding(t *testing.T) {
	tests := []struct {
		name      string
		raw       string
		want      []float64
		wantError bool
	}{
		{
			name: "空文字はnil",
			raw:  "   ",
			want: nil,
		},
		{
			name: "有効なJSON配列",
			raw:  "[0.1, 0.2, 0.3]",
			want: []float64{0.1, 0.2, 0.3},
		},
		{
			name:      "不正なJSON",
			raw:       "{bad json}",
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := analysis.ParseEmbedding(tt.raw)
			if tt.wantError {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("embedding mismatch: got=%v want=%v", got, tt.want)
			}
		})
	}
}

func TestCosineSimilarityService(t *testing.T) {
	tests := []struct {
		name string
		a    []float64
		b    []float64
		want float64
	}{
		{
			name: "同一ベクトルは1",
			a:    []float64{1, 2, 3},
			b:    []float64{1, 2, 3},
			want: 1,
		},
		{
			name: "長さ不一致は0",
			a:    []float64{1, 2},
			b:    []float64{1, 2, 3},
			want: 0,
		},
		{
			name: "ゼロノルムは0",
			a:    []float64{0, 0},
			b:    []float64{1, 2},
			want: 0,
		},
		{
			name: "負値方向はclampされ0",
			a:    []float64{1, 0},
			b:    []float64{-1, 0},
			want: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := analysis.CosineSimilarity(tt.a, tt.b)
			if math.Abs(got-tt.want) > 1e-9 {
				t.Fatalf("cosine mismatch: got=%v want=%v", got, tt.want)
			}
		})
	}
}

func TestClamp01(t *testing.T) {
	tests := []struct {
		name  string
		value float64
		want  float64
	}{
		{name: "下限以下", value: -0.1, want: 0},
		{name: "範囲内", value: 0.25, want: 0.25},
		{name: "上限以上", value: 1.2, want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := analysis.Clamp01(tt.value)
			if got != tt.want {
				t.Fatalf("clamp mismatch: got=%v want=%v", got, tt.want)
			}
		})
	}
}

func TestAverageCategoryScore(t *testing.T) {
	tests := []struct {
		name       string
		scoreMap   map[string]float64
		categories []string
		want       float64
	}{
		{
			name:       "カテゴリ空",
			scoreMap:   map[string]float64{"技術志向": 80},
			categories: nil,
			want:       0,
		},
		{
			name: "一部カテゴリのみ存在",
			scoreMap: map[string]float64{
				"技術志向": 80,
			},
			categories: []string{"技術志向", "成長志向"},
			want:       0.8,
		},
		{
			name: "100超えスコアはclamp",
			scoreMap: map[string]float64{
				"技術志向": 120,
				"成長志向": 100,
			},
			categories: []string{"技術志向", "成長志向"},
			want:       1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := analysis.AverageCategoryScore(tt.scoreMap, tt.categories)
			if math.Abs(got-tt.want) > 1e-9 {
				t.Fatalf("average mismatch: got=%v want=%v", got, tt.want)
			}
		})
	}
}

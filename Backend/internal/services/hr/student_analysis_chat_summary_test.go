package hr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"Backend/domain/repository"
	"Backend/internal/models"
	openaiPkg "Backend/internal/openai"
	"Backend/internal/services/analysis"

	goopenai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// memConversationContexts は、要約の列だけを持つ会話コンテキストの偽物。
type memConversationContexts struct {
	repository.ConversationContextRepository
	summary string
}

func (m *memConversationContexts) GetBySessionID(sessionID string) (*models.ConversationContext, error) {
	return &models.ConversationContext{SessionID: sessionID, LlmSummary: m.summary}, nil
}

func (m *memConversationContexts) SetSessionSummary(_ uint, _ string, summary string) error {
	m.summary = summary
	return nil
}

// fixedWeightScores は、分析の計算に使うスコアを固定で返す。
type fixedWeightScores struct {
	repository.UserWeightScoreRepository
}

func (fixedWeightScores) FindByUserAndSession(userID uint, sessionID string) ([]models.UserWeightScore, error) {
	return []models.UserWeightScore{{UserID: userID, SessionID: sessionID, WeightCategory: "技術志向", Score: 80}}, nil
}

func (f fixedWeightScores) FindTopCategories(userID uint, sessionID string, _ int) ([]models.UserWeightScore, error) {
	return f.FindByUserAndSession(userID, sessionID)
}

// fixedChatMessages は、学生の発言（合成データ）を返す。
type fixedChatMessages struct {
	repository.ChatMessageRepository
}

func (fixedChatMessages) FindBySessionIDForUser(string, uint) ([]models.ChatMessage, error) {
	return []models.ChatMessage{{Role: "user", Content: "新しい技術に挑戦したいです。"}}, nil
}

func (f fixedChatMessages) FindRecentBySessionIDForUser(sessionID string, userID uint, _ int) ([]models.ChatMessage, error) {
	return f.FindBySessionIDForUser(sessionID, userID)
}

// 学生が結果画面を開いても（BuildAnalysisSummary）、教員画面のチャット要約を上書きしない（SOCAIAGENT-1031）。
func TestLoadChatSummary_AfterStudentOpensAnalysis(t *testing.T) {
	const chatCompleted = `{"strengths":"粘り強く取り組める","weaknesses":"緊張しやすい","recommended_working_style":"チームで相談しながら進める"}`
	// 以前の分析が保存していた形（strengths が配列）。修復は対象外で、読めないものは出さない。
	const legacyArray = `{"strengths":["技術志向"],"concerns":["面接準備不足"],"recommended_working_style":"協調"}`

	tests := []struct {
		name   string
		stored string
		want   *ChatSummaryView
	}{
		{
			name:   "チャット完了時の要約は、結果画面を開いた後も読める",
			stored: chatCompleted,
			want: &ChatSummaryView{
				Strengths:               "粘り強く取り組める",
				Weaknesses:              "緊張しやすい",
				RecommendedWorkingStyle: "チームで相談しながら進める",
			},
		},
		{
			name:   "既に配列形式で保存された要約は表示しない",
			stored: legacyArray,
			want:   nil,
		},
		{
			name:   "要約が無い学生は表示しない",
			stored: "",
			want:   nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// 呼ばれたら以前と同じ配列形式の要約を返す AI。呼ばれないことを数える。
			var aiCalls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				aiCalls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(goopenai.ChatCompletionResponse{
					Choices: []goopenai.ChatCompletionChoice{{
						Message:      goopenai.ChatCompletionMessage{Role: "assistant", Content: legacyArray},
						FinishReason: "stop",
					}},
				})
			}))
			t.Cleanup(srv.Close)

			contexts := &memConversationContexts{summary: tt.stored}
			analysisSvc := analysis.NewAnalysisScoringService(
				fixedWeightScores{}, fixedChatMessages{}, nil, contexts, nil, nil, nil,
				openaiPkg.NewWithBaseURL(srv.URL, "gpt-4o"), nil,
			)

			// 学生が結果画面を開く
			_, err := analysisSvc.BuildAnalysisSummary(context.Background(), 5, "session-1")
			require.NoError(t, err)

			assert.Zero(t, aiCalls.Load(), "分析で AI を呼んでいる")
			assert.Equal(t, tt.stored, contexts.summary, "保存済みの要約を書き換えている")

			// 教員が学生詳細を開く
			hrSvc := &StudentAnalysisService{conversationContextRepo: contexts}
			assert.Equal(t, tt.want, hrSvc.loadChatSummary("session-1"))
		})
	}
}

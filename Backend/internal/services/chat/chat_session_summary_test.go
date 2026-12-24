package chat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Backend/domain/repository"
	"Backend/internal/models"
	"Backend/internal/openai"
)

func TestSessionSummaryForResponse_MissingDepsReturnsNil(t *testing.T) {
	s := &ChatService{}
	if got := s.sessionSummaryForResponse(context.Background(), 1, "s1"); got != nil {
		t.Fatalf("got %#v, want nil", got)
	}
}

// summaryTopScoreRepo は FindTopCategories の引数と戻り値だけを持つ。
type summaryTopScoreRepo struct {
	repository.UserWeightScoreRepository
	top       []models.UserWeightScore
	err       error
	gotLimit  int
	allCalled bool
}

func (r *summaryTopScoreRepo) FindTopCategories(_ uint, _ string, limit int) ([]models.UserWeightScore, error) {
	r.gotLimit = limit
	return r.top, r.err
}
func (r *summaryTopScoreRepo) FindByUserAndSession(uint, string) ([]models.UserWeightScore, error) {
	r.allCalled = true
	return nil, nil
}

// summaryContextRepo は要約の保存回数を数える。
type summaryContextRepo struct {
	repository.ConversationContextRepository
	saved int
}

func (r *summaryContextRepo) SetSessionSummary(uint, string, string) error {
	r.saved++
	return nil
}

// TestBuildAndSaveSessionSummary は上位3カテゴリを点数順で渡し、取得エラー時は LLM を呼ばないこと(SOCAIAGENT-1073)。
func TestBuildAndSaveSessionSummary(t *testing.T) {
	const summaryJSON = `{"strengths":"s","weaknesses":"w","recommended_working_style":"r"}`
	tests := []struct {
		name          string
		top           []models.UserWeightScore
		repoErr       error
		wantErr       bool
		wantLLMCalls  int
		wantSaved     int
		wantTopScores string
	}{
		{
			name: "点数順の上位3件がその順でLLMに渡る",
			top: []models.UserWeightScore{
				{WeightCategory: "技術志向", Score: 90},
				{WeightCategory: "協調性", Score: 80},
				{WeightCategory: "安定志向", Score: 60},
			},
			wantLLMCalls:  1,
			wantSaved:     1,
			wantTopScores: "- 技術志向: 90\n- 協調性: 80\n- 安定志向: 60",
		},
		{
			name:         "スコア取得のDBエラーはエラーを返しLLMも保存も呼ばない",
			repoErr:      errors.New("connection reset"),
			wantErr:      true,
			wantLLMCalls: 0,
			wantSaved:    0,
		},
		{
			name:          "スコア0件でも要約を作る",
			wantLLMCalls:  1,
			wantSaved:     1,
			wantTopScores: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var llmCalls int
			var gotPrompt string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				llmCalls++
				body, _ := io.ReadAll(r.Body)
				gotPrompt = string(body)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{{"message": map[string]any{"content": summaryJSON}}},
					"usage":   map[string]any{"prompt_tokens": 1, "completion_tokens": 1},
				})
			}))
			t.Cleanup(srv.Close)

			scoreRepo := &summaryTopScoreRepo{top: tt.top, err: tt.repoErr}
			ctxRepo := &summaryContextRepo{}
			s := &ChatService{
				aiClient:                openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"),
				chatMessageRepo:         recalculationChatMessageRepository{},
				userWeightScoreRepo:     scoreRepo,
				conversationContextRepo: ctxRepo,
			}

			summary, err := s.buildAndSaveSessionSummary(guardedCtx(), 1, "s1")
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr && !errors.Is(err, tt.repoErr) {
				t.Fatalf("err = %v, want wrap of %v", err, tt.repoErr)
			}
			if tt.wantErr && summary != nil {
				t.Fatalf("summary = %#v, want nil", summary)
			}
			if llmCalls != tt.wantLLMCalls {
				t.Fatalf("LLM calls = %d, want %d", llmCalls, tt.wantLLMCalls)
			}
			if ctxRepo.saved != tt.wantSaved {
				t.Fatalf("SetSessionSummary calls = %d, want %d", ctxRepo.saved, tt.wantSaved)
			}
			if scoreRepo.gotLimit != 3 || scoreRepo.allCalled {
				t.Fatalf("limit = %d, FindByUserAndSession called = %v; want FindTopCategories(…,3) only", scoreRepo.gotLimit, scoreRepo.allCalled)
			}
			if tt.wantLLMCalls == 0 {
				return
			}
			// top_scores は JSON 文字列としてプロンプトに埋め込まれ、さらにリクエスト JSON に入る。
			inner, _ := json.Marshal(map[string]any{"top_scores": tt.wantTopScores})
			want, _ := json.Marshal(string(inner))
			if !strings.Contains(gotPrompt, strings.Trim(string(want), `"`)) {
				t.Fatalf("prompt does not contain top_scores %q\nprompt: %s", tt.wantTopScores, gotPrompt)
			}
		})
	}
}

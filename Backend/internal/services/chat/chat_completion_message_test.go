package chat

import (
	"context"
	"strings"
	"testing"

	"Backend/domain/repository"
	"Backend/internal/models"
)

type completionMessageRepo struct {
	repository.ChatMessageRepository
	saved []string
}

func (r *completionMessageRepo) Create(msg *models.ChatMessage) error {
	r.saved = append(r.saved, msg.Content)
	return nil
}

// SOCAIAGENT-1012: 診断完了の案内で「最適」と断定しない。先頭の「分析が完了しました」は、
// フロントが履歴から完了を判定する目印なので残す。完了の 2 つの経路で、返す文と保存する文を確かめる。
func TestChatCompletionMessage_NotAssertiveAndKeepsMarker(t *testing.T) {
	spread := []models.UserWeightScore{sc("a", 80), sc("b", 30), sc("c", 55), sc("d", 60), sc("e", 45), sc("f", 70)}
	req := ChatRequest{UserID: 1, SessionID: "s"}
	cases := []struct {
		name string
		run  func(*ChatService) (*ChatResponse, bool)
	}{
		{"フェーズを全部終えた（all phases completed）", func(s *ChatService) (*ChatResponse, bool) {
			resp, err := s.handleAllPhasesCompletedFromPhaseError(context.Background(), req, nil)
			return resp, err == nil
		}},
		{"判定できた（回答数から完了）", func(s *ChatService) (*ChatResponse, bool) {
			phases, _ := s.phaseRepo.FindAll()
			return s.handleAllPhasesCompletedFromCount(context.Background(), req, nil, phases)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newJudgmentService([]int{4, 2, 3}, spread...)
			repo := &completionMessageRepo{}
			s.chatMessageRepo = repo
			resp, ok := tc.run(s)
			if !ok || resp == nil || !resp.IsComplete {
				t.Fatalf("完了にならない: resp=%+v ok=%v", resp, ok)
			}
			if len(repo.saved) != 1 || repo.saved[0] != resp.Response {
				t.Fatalf("保存した文と返した文が違う: saved=%q resp=%q", repo.saved, resp.Response)
			}
			if strings.Contains(resp.Response, "最適") {
				t.Errorf("「最適」と断定している: %q", resp.Response)
			}
			if !strings.HasPrefix(resp.Response, "分析が完了しました") {
				t.Errorf("完了の目印「分析が完了しました」で始まらない: %q", resp.Response)
			}
		})
	}
}

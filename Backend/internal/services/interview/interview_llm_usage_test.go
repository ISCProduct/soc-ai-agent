package interview

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"Backend/internal/openai"
	"Backend/internal/usagectx"
)

// 面接官の応答（LLM）の使用量が、機能名 interview_turn を付けて記録されることを確かめる（SOCAIAGENT-993）。
// 音声認識・音声合成と同じく費用画面・AI 予算に出るようにする。
func TestChatInterview_RecordsUsageWithInterviewFeature(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"gpt-4o-mini-2024-07-18","choices":[{"message":{"content":"ありがとうございます。"}}],"usage":{"prompt_tokens":321,"completion_tokens":45}}`))
	}))
	defer server.Close()

	cli := openai.NewWithBaseURL(server.URL, "gpt-4o-mini")
	var got []openai.Usage
	cli.OnUsage = func(u openai.Usage) { got = append(got, u) }
	s := &InterviewService{openaiClient: cli}

	// 呼び出し元（StartTurn・Turn）と同じく、学生の発話の伏字のガードを付けて呼ぶ
	ctx := openai.WithInputGuard(context.Background(), func(text string) (string, error) { return text, nil })
	text, _, err := s.chatInterview(ctx, "あなたは面接官です", []map[string]string{{"role": "user", "content": "よろしくお願いします"}})
	if err != nil {
		t.Fatalf("chatInterview: %v", err)
	}
	if text != "ありがとうございます。" {
		t.Fatalf("応答 = %q", text)
	}
	if len(got) != 1 {
		t.Fatalf("使用量の記録 = %d 件, want 1", len(got))
	}
	u := got[0]
	if u.Feature != usagectx.FeatureInterviewTurn {
		t.Errorf("feature = %q, want %q", u.Feature, usagectx.FeatureInterviewTurn)
	}
	if u.PromptTokens != 321 || u.CompletionTokens != 45 {
		t.Errorf("トークン数 = %d / %d, want 321 / 45", u.PromptTokens, u.CompletionTokens)
	}
	if u.Model != "gpt-4o-mini-2024-07-18" {
		t.Errorf("model = %q（応答のモデル名を使う）", u.Model)
	}
}

// 応答がエラーなら、使用量は記録しない（課金されない応答を数えない）。
func TestChatInterview_DoesNotRecordUsageOnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	cli := openai.NewWithBaseURL(server.URL, "gpt-4o-mini")
	var got []openai.Usage
	cli.OnUsage = func(u openai.Usage) { got = append(got, u) }
	s := &InterviewService{openaiClient: cli}

	ctx := openai.WithInputGuard(context.Background(), func(text string) (string, error) { return text, nil })
	if _, _, err := s.chatInterview(ctx, "あなたは面接官です", nil); err == nil {
		t.Fatal("500 ならエラーを返す")
	}
	if len(got) != 0 {
		t.Fatalf("エラーの応答を記録した: %+v", got)
	}
}

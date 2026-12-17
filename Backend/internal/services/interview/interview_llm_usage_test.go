package interview

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"Backend/internal/aifailover"
	"Backend/internal/aimodel"
	"Backend/internal/openai"
	"Backend/internal/usagectx"
)

// 面接官の応答（LLM）の使用量が、機能名 interview_turn を付けて記録されることを確かめる（SOCAIAGENT-993）。
// 音声認識・音声合成と同じく費用画面・AI 予算に出るようにする。

const interviewChatOK = `{"model":"gpt-4o-mini-2024-07-18","choices":[{"message":{"content":"ありがとうございます。"}}],` +
	`"usage":{"prompt_tokens":321,"completion_tokens":45,"prompt_tokens_details":{"cached_tokens":128}}}`

func chatServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// withPassGuard は呼び出し元（StartTurn・Turn）と同じく、学生の発話の伏字のガードを付ける。
func withPassGuard() context.Context {
	return openai.WithInputGuard(context.Background(), func(text string) (string, error) { return text, nil })
}

func recordUsage(cli *openai.Client) *[]openai.Usage {
	var got []openai.Usage
	cli.OnUsage = func(u openai.Usage) { got = append(got, u) }
	return &got
}

func assertInterviewUsage(t *testing.T, got []openai.Usage) openai.Usage {
	t.Helper()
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
	return u
}

func TestChatInterview_RecordsUsageWithInterviewFeature(t *testing.T) {
	cli := openai.NewWithBaseURL(chatServer(t, http.StatusOK, interviewChatOK).URL, "gpt-4o-mini")
	got := recordUsage(cli)
	s := &InterviewService{openaiClient: cli}

	text, _, err := s.chatInterview(withPassGuard(), "あなたは面接官です", []map[string]string{{"role": "user", "content": "よろしくお願いします"}})
	if err != nil {
		t.Fatalf("chatInterview: %v", err)
	}
	if text != "ありがとうございます。" {
		t.Fatalf("応答 = %q", text)
	}
	u := assertInterviewUsage(t, *got)
	if want := aimodel.For(aimodel.StageInterviewResponse); u.Model != want {
		t.Errorf("model = %q, want %q（応答の model ではなく送ったモデル名）", u.Model, want)
	}
	if !u.CacheHit {
		t.Error("cached_tokens があるのに CacheHit が false")
	}
	if u.ViaFallback {
		t.Error("フォールバックしていないのに ViaFallback が true")
	}
}

// 本番の経路（OpenAI の障害時にローカルへ縮退する aifailover を通す）でも、同じく記録する。
func TestChatInterview_RecordsUsageThroughSpeechFailover(t *testing.T) {
	cli := openai.NewWithBaseURL(chatServer(t, http.StatusOK, interviewChatOK).URL, "gpt-4o-mini")
	got := recordUsage(cli)
	var localHits int32
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&localHits, 1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(local.Close)
	speech := aifailover.New(cli, aifailover.Config{
		LLMBaseURL: local.URL, BreakerThreshold: 3, BreakerCooldown: time.Minute,
		PrimaryTimeout: 5 * time.Second, LocalTimeout: 5 * time.Second,
	})
	s := &InterviewService{openaiClient: cli, speech: speech}

	text, out, err := s.chatInterview(withPassGuard(), "あなたは面接官です", []map[string]string{{"role": "user", "content": "よろしくお願いします"}})
	if err != nil {
		t.Fatalf("chatInterview: %v", err)
	}
	if text != "ありがとうございます。" || out.Local || atomic.LoadInt32(&localHits) != 0 {
		t.Fatalf("OpenAI の応答を使っていない: text=%q local=%v hits=%d", text, out.Local, localHits)
	}
	assertInterviewUsage(t, *got)
}

// 200 で choices が空でも課金されているので、エラーを返しつつ使用量は記録する。
func TestChatInterview_RecordsUsageWhenChoicesEmpty(t *testing.T) {
	cli := openai.NewWithBaseURL(chatServer(t, http.StatusOK, `{"choices":[],"usage":{"prompt_tokens":321,"completion_tokens":45}}`).URL, "gpt-4o-mini")
	got := recordUsage(cli)
	s := &InterviewService{openaiClient: cli}

	if _, _, err := s.chatInterview(withPassGuard(), "あなたは面接官です", nil); err == nil {
		t.Fatal("choices が空ならエラーを返す")
	}
	assertInterviewUsage(t, *got)
}

type allowFallback struct{}

func (allowFallback) AllowFallback() (bool, string) { return true, "" }

// ローカルの推論先が落ちて OpenAI へフォールバックしたら、課金先を OpenAI として記録する。
func TestChatInterview_RecordsFallbackAsOpenAI(t *testing.T) {
	local := chatServer(t, http.StatusInternalServerError, `{"error":{"message":"local failure"}}`)
	var fallbackHits int32
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&fallbackHits, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(interviewChatOK))
	}))
	t.Cleanup(fallback.Close)

	for _, k := range []string{
		"AI_PROVIDER", "AI_BASE_URL", "AI_FALLBACK_PROVIDER", "AI_FALLBACK_MODEL", "OPENAI_FALLBACK_ENABLED",
		"OPENAI_FALLBACK_MAX_REQUESTS_PER_MINUTE", "OPENAI_DAILY_HARD_LIMIT_USD", "OPENAI_MONTHLY_HARD_LIMIT_USD",
	} {
		t.Setenv(k, "")
	}
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("AI_TEXT_PROVIDER", "local")
	t.Setenv("AI_TEXT_BASE_URL", local.URL)
	t.Setenv("AI_FALLBACK_BASE_URL", fallback.URL)

	cli, err := openai.NewFromEnv("")
	if err != nil {
		t.Fatal(err)
	}
	cli.SetFallbackGuard(allowFallback{})
	got := recordUsage(cli)
	s := &InterviewService{openaiClient: cli}

	if _, _, err := s.chatInterview(withPassGuard(), "あなたは面接官です", nil); err != nil {
		t.Fatalf("フォールバックで応答が返らない: %v", err)
	}
	if atomic.LoadInt32(&fallbackHits) != 1 {
		t.Fatalf("フォールバック先への送信 = %d 回, want 1", fallbackHits)
	}
	u := assertInterviewUsage(t, *got)
	if !u.ViaFallback || u.Provider != "openai" {
		t.Errorf("ViaFallback=%v provider=%q, want true と openai（課金先は OpenAI）", u.ViaFallback, u.Provider)
	}
}

// 応答がエラーなら、使用量は記録しない（課金されない応答を数えない）。
func TestChatInterview_DoesNotRecordUsageOnError(t *testing.T) {
	cli := openai.NewWithBaseURL(chatServer(t, http.StatusInternalServerError, "").URL, "gpt-4o-mini")
	got := recordUsage(cli)
	s := &InterviewService{openaiClient: cli}

	if _, _, err := s.chatInterview(withPassGuard(), "あなたは面接官です", nil); err == nil {
		t.Fatal("500 ならエラーを返す")
	}
	if len(*got) != 0 {
		t.Fatalf("エラーの応答を記録した: %+v", *got)
	}
}

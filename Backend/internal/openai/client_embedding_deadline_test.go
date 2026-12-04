package openai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// shortenEmbeddingDeadlines はテストの間だけ Embedding の期限と待ち時間を短くする。
func shortenEmbeddingDeadlines(t *testing.T, call, attempt time.Duration) {
	t.Helper()
	prevCall, prevAttempt, prevMin, prevBackoff := embeddingCallTimeout, embeddingAttemptCap, llmMinAttemptRemaining, chatCompletionBackoff
	embeddingCallTimeout, embeddingAttemptCap, llmMinAttemptRemaining = call, attempt, time.Millisecond
	chatCompletionBackoff = func(int) time.Duration { return time.Millisecond }
	t.Cleanup(func() {
		embeddingCallTimeout, embeddingAttemptCap, llmMinAttemptRemaining, chatCompletionBackoff = prevCall, prevAttempt, prevMin, prevBackoff
	})
}

// 応答しない相手への Embedding は、期限で打ち切られてエラーになる（SOCAIAGENT-656）。
func TestEmbedding_TimesOutWhenServerHangs(t *testing.T) {
	shortenEmbeddingDeadlines(t, 300*time.Millisecond, 100*time.Millisecond)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)
	cli := NewWithBaseURL(srv.URL, "gpt-4o-mini")

	started := time.Now()
	_, err := cli.Embedding(context.Background(), "テキスト")

	if !errors.Is(err, ErrAICallTimeout) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("期限切れのエラーにならない: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("打ち切りまでが長すぎる: %s", elapsed)
	}
}

// 一時的な失敗（5xx）は送り直し、429 以外の 4xx は送り直さない（チャットの経路と同じ。SOCAIAGENT-655）。
func TestEmbedding_RetriesOnlyRetryableErrors(t *testing.T) {
	tests := []struct {
		name      string
		status    []int // 試行ごとの応答。尽きたら成功
		wantErr   bool
		wantCalls int32
	}{
		{name: "503 のあと成功", status: []int{http.StatusServiceUnavailable}, wantCalls: 2},
		{name: "400 は送り直さない", status: []int{http.StatusBadRequest, http.StatusBadRequest}, wantErr: true, wantCalls: 1},
		{name: "上限の回数で止める", status: []int{500, 500, 500, 500}, wantErr: true, wantCalls: int32(embeddingMaxAttempts)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shortenEmbeddingDeadlines(t, 5*time.Second, time.Second)
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				n := int(calls.Add(1))
				w.Header().Set("Content-Type", "application/json")
				if n <= len(tt.status) {
					w.WriteHeader(tt.status[n-1])
					_, _ = w.Write([]byte(`{"error":{"message":"x"}}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":[{"embedding":[0.1,0.2]}],"usage":{"prompt_tokens":3,"total_tokens":3}}`))
			}))
			defer srv.Close()
			cli := NewWithBaseURL(srv.URL, "gpt-4o-mini")

			got, err := cli.Embedding(context.Background(), "テキスト")

			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && len(got) != 2 {
				t.Fatalf("埋め込みが返らない: %v", got)
			}
			if calls.Load() != tt.wantCalls {
				t.Fatalf("呼び出し回数 = %d, want %d", calls.Load(), tt.wantCalls)
			}
		})
	}
}

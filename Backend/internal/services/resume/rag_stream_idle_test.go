package resume

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"
)

// newRAGStreamServer は handler を RAG の /resume/review/stream として立て、RAG_REVIEW_URL を向ける。
func newRAGStreamServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(handler))
	t.Cleanup(srv.Close)
	t.Setenv("RAG_REVIEW_URL", srv.URL)
	t.Setenv("RESUME_RAG_STREAM_IDLE_SECONDS", "1")
}

func writeSSE(w http.ResponseWriter, payload string) {
	_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

// 接続だけ保持して何も送らない RAG は、無通信の上限で切断される（SOCAIAGENT-656）。
func TestFetchRAGReportStream_IdleTimeout(t *testing.T) {
	tests := []struct {
		name string
		// headerFirst なら、ヘッダーと1チャンクを送ってから黙る。false ならヘッダーも送らない
		headerFirst bool
	}{
		{name: "本文の途中で黙る", headerFirst: true},
		{name: "ヘッダーも返さない", headerFirst: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			release := make(chan struct{})
			newRAGStreamServer(t, func(w http.ResponseWriter, r *http.Request) {
				if tt.headerFirst {
					w.Header().Set("Content-Type", "text/event-stream")
					writeSSE(w, `{"type":"chunk","text":"前半"}`)
				}
				select {
				case <-r.Context().Done():
				case <-release:
				}
			})
			defer close(release)
			before := runtime.NumGoroutine()
			s := &ResumeService{}

			started := time.Now()
			body, err := s.fetchRAGReportStream(context.Background(), "本文", "テスト社", "", "", 0)
			if err == nil {
				_, err = io.ReadAll(body)
				body.Close()
			}

			if !errors.Is(err, ErrRAGStreamIdle) {
				t.Fatalf("無通信の上限で切れない: %v", err)
			}
			if elapsed := time.Since(started); elapsed > 4*time.Second {
				t.Fatalf("切断までが長すぎる: %s", elapsed)
			}
			// 切断のあと、読み取りの goroutine が残らない（接続の後片付けを待つ）
			deadline := time.Now().Add(2 * time.Second)
			for runtime.NumGoroutine() > before+2 && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			if after := runtime.NumGoroutine(); after > before+2 {
				t.Fatalf("goroutine が残っている: before=%d after=%d", before, after)
			}
		})
	}
}

// 送り続けている間は、無通信の上限を超える長さでも切らない（長い生成を切らない）。
func TestStreamRAGReport_KeepsStreamingWhileDataFlows(t *testing.T) {
	newRAGStreamServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i := range 5 { // 0.4秒おきに5回で、全体は無通信の上限（1秒）より長い
			writeSSE(w, fmt.Sprintf(`{"type":"chunk","text":"%d"}`, i))
			time.Sleep(400 * time.Millisecond)
		}
		writeSSE(w, `{"type":"done"}`)
	})
	s := &ResumeService{}
	rec := httptest.NewRecorder()

	report := s.streamRAGReport(context.Background(), rec, "本文", "テスト社", "", "", 0)

	if report != "01234" {
		t.Fatalf("途中で切られた: %q", report)
	}
}

// 無通信で切れたら、途中までのレポートは採点に使わず（取得の失敗と同じ扱い）、画面には打ち切りを書き添える。
func TestStreamRAGReport_DiscardsPartialReportOnIdle(t *testing.T) {
	release := make(chan struct{})
	newRAGStreamServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSE(w, `{"type":"chunk","text":"前半"}`)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	})
	defer close(release)
	s := &ResumeService{}

	rec := httptest.NewRecorder()

	report := s.streamRAGReport(context.Background(), rec, "本文", "テスト社", "", "", 0)

	if report != "" {
		t.Fatalf("途中までのレポートを採点に渡している: %q", report)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "前半") || !strings.Contains(body, "途中で打ち切られました") {
		t.Fatalf("届いた分と打ち切りの一文が画面へ送られていない:\n%s", body)
	}
}

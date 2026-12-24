package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// SOCAIAGENT-1026: Responses API を stream:true で呼ぶ JSON mode の関数。

func sseEvent(typ string, payload map[string]any) string {
	payload["type"] = typ
	b, _ := json.Marshal(payload)
	return fmt.Sprintf("event: %s\ndata: %s\n\n", typ, b)
}

func TestResponsesJSONStreamWithMaxTokens(t *testing.T) {
	t.Run("deltaを順に渡し、連結した全文を返す", func(t *testing.T) {
		var gotStream atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			if v, _ := req["stream"].(bool); v {
				gotStream.Store(true)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, sseEvent("response.output_text.delta", map[string]any{"delta": `{"a":`}))
			_, _ = io.WriteString(w, sseEvent("response.output_text.delta", map[string]any{"delta": `1}`}))
			_, _ = io.WriteString(w, sseEvent("response.completed", map[string]any{"response": map[string]any{"usage": map[string]int{"input_tokens": 3, "output_tokens": 2}}}))
		}))
		defer srv.Close()
		cli := NewWithBaseURL(srv.URL, "gpt-4o-mini")

		var deltas []string
		ctx := WithTruncationFlag(context.Background())
		got, err := cli.ResponsesJSONStreamWithMaxTokens(ctx, "JSON", "u", 0.01, 100, func(d string) { deltas = append(deltas, d) })
		if err != nil {
			t.Fatal(err)
		}
		if got != `{"a":1}` || strings.Join(deltas, "") != got || len(deltas) != 2 {
			t.Errorf("got=%q deltas=%v", got, deltas)
		}
		if !gotStream.Load() {
			t.Error("stream:true で送っていない")
		}
		if OutputTruncated(ctx) {
			t.Error("切れていないのに切れフラグが立った")
		}
	})

	t.Run("max_output_tokensで途中終了したら切れフラグが立つ", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, sseEvent("response.output_text.delta", map[string]any{"delta": `{"a":`}))
			_, _ = io.WriteString(w, sseEvent("response.incomplete", map[string]any{"response": map[string]any{"incomplete_details": map[string]string{"reason": "max_output_tokens"}}}))
		}))
		defer srv.Close()
		cli := NewWithBaseURL(srv.URL, "gpt-4o-mini")
		ctx := WithTruncationFlag(context.Background())
		got, err := cli.ResponsesJSONStreamWithMaxTokens(ctx, "JSON", "u", 0.01, 100, func(string) {})
		if err != nil || got != `{"a":` {
			t.Fatalf("got=%q err=%v", got, err)
		}
		if !OutputTruncated(ctx) {
			t.Error("切れフラグが立っていない")
		}
	})

	t.Run("ストリームが失敗したら非ストリームに1回だけ切り替える", func(t *testing.T) {
		var streamCalls, plainCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			if v, _ := req["stream"].(bool); v {
				streamCalls.Add(1)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			plainCalls.Add(1)
			_, _ = w.Write([]byte(`{"output_text":"{\"ok\":true}"}`))
		}))
		defer srv.Close()
		cli := NewWithBaseURL(srv.URL, "gpt-4o-mini")
		got, err := cli.ResponsesJSONStreamWithMaxTokens(context.Background(), "JSON", "u", 0.01, 100, func(string) {})
		if err != nil || got != `{"ok":true}` {
			t.Fatalf("got=%q err=%v", got, err)
		}
		if streamCalls.Load() != 1 || plainCalls.Load() != 1 {
			t.Errorf("stream=%d plain=%d, want 1/1", streamCalls.Load(), plainCalls.Load())
		}
	})
}

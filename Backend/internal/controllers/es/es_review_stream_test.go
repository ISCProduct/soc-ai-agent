package es

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestReviewStream_RelaysEvaluationThenComplete(t *testing.T) {
	const evalJSON = `{"specificity_score":7,"star_score":6,"length_balance_score":5,"feedback":"評価","improved_text":""}`
	const completeJSON = `{"specificity_score":7,"star_score":6,"length_balance_score":5,"feedback":"評価","improved_text":"改善後"}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/es/review/stream" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"type\":\"evaluation\",\"result\":%s}\n\n", evalJSON)
		fmt.Fprintf(w, "data: {\"type\":\"complete\",\"result\":%s,\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":2,\"calls\":2,\"prompt_version\":\"es_review_v6\"}}\n\n", completeJSON)
	}))
	defer srv.Close()
	t.Setenv("RAG_REVIEW_URL", srv.URL)

	ctx, rec := newCtx(http.MethodPost, "/api/es/review/stream", `{"es_text":"元の文章"}`)
	if err := NewESReviewController(nil).ReviewStream(ctx); err != nil {
		t.Fatalf("ReviewStream: %v", err)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"type":"evaluation"`) || !strings.Contains(body, `"type":"complete"`) {
		t.Fatalf("stream body = %s", body)
	}
	var hasFmt bool
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var evt struct {
			Type   string         `json:"type"`
			Result map[string]any `json:"result"`
		}
		if err := json.Unmarshal([]byte(line[6:]), &evt); err != nil {
			continue
		}
		if evt.Type == "evaluation" && evt.Result["format_findings"] != nil {
			hasFmt = true
		}
	}
	if !hasFmt {
		t.Fatal("evaluation に format_findings が付いていない")
	}
}

func TestReviewStream_ImproveErrorForwarded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: {\"type\":\"improve_error\",\"message\":\"改善側で失敗\"}\n\n")
	}))
	defer srv.Close()
	t.Setenv("RAG_REVIEW_URL", srv.URL)

	ctx, rec := newCtx(http.MethodPost, "/api/es/review/stream", `{"es_text":"元の文章"}`)
	if err := NewESReviewController(nil).ReviewStream(ctx); err != nil {
		t.Fatalf("ReviewStream: %v", err)
	}
	if !strings.Contains(rec.Body.String(), "改善側で失敗") {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

// 無通信の上限より長くかかっても、RAG のハートビート（SSE コメント行）があれば切れず、
// ブラウザ側にもコメント行を流して経路上の無通信切断を防ぐ。
func TestReviewStream_KeepaliveExtendsIdleTimeout(t *testing.T) {
	const evalJSON = `{"specificity_score":7,"star_score":6,"length_balance_score":5,"feedback":"評価","improved_text":""}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		for range 5 {
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			f.Flush()
			time.Sleep(300 * time.Millisecond)
		}
		_, _ = fmt.Fprintf(w, "data: {\"type\":\"evaluation\",\"result\":%s}\n\n", evalJSON)
		_, _ = fmt.Fprint(w, "data: {\"type\":\"improve_error\",\"message\":\"改善側で失敗\"}\n\n")
	}))
	defer srv.Close()
	t.Setenv("RAG_REVIEW_URL", srv.URL)
	t.Setenv("RESUME_RAG_STREAM_IDLE_SECONDS", "1")

	ctx, rec := newCtx(http.MethodPost, "/api/es/review/stream", `{"es_text":"元の文章"}`)
	if err := NewESReviewController(nil).ReviewStream(ctx); err != nil {
		t.Fatalf("ReviewStream: %v", err)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"type":"evaluation"`) || !strings.Contains(body, "改善側で失敗") {
		t.Fatalf("ハートビートがあるのに切れた: body = %s", body)
	}
	if !strings.Contains(body, ": keepalive\n\n") {
		t.Fatalf("ブラウザへハートビートを流していない: body = %s", body)
	}
}

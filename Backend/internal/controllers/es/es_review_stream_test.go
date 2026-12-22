package es

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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

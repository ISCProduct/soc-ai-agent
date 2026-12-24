package resume

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Backend/internal/openai"
	"Backend/internal/usagectx"
)

// RAG の使用量（企業情報の Web Search・要約・レポートの生成）を、職務経歴書レビューの機能名で記録する（SOCAIAGENT-555）。
const ragUsageJSON = `{"model":"gpt-4o-mini","prompt_tokens":30100,"completion_tokens":900,"calls":3,"web_search_calls":2,` +
	`"by_model":[{"model":"gpt-4o-mini","prompt_tokens":30100,"completion_tokens":900,"calls":3,"web_search_calls":2}]}`

func newUsageRecordingService() (*ResumeService, *[]openai.Usage) {
	var got []openai.Usage
	return &ResumeService{aiClient: &openai.Client{OnUsage: func(u openai.Usage) { got = append(got, u) }}}, &got
}

func assertRecordedRAGUsage(t *testing.T, got []openai.Usage) {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("記録した行の数 = %d, want 1: %+v", len(got), got)
	}
	u := got[0]
	if u.Feature != usagectx.FeatureResumeReview || u.PromptTokens != 30100 || u.CompletionTokens != 900 || u.WebSearchCalls != 2 {
		t.Fatalf("記録した使用量 = %+v", u)
	}
}

func TestFetchRAGReport_RecordsUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"report":"レポート","usage":` + ragUsageJSON + `}`))
	}))
	defer srv.Close()
	t.Setenv("RAG_REVIEW_URL", srv.URL)
	s, got := newUsageRecordingService()

	report, err := s.fetchRAGReport(context.Background(), "本文", "テスト社", "", "", 0)

	if err != nil || report != "レポート" {
		t.Fatalf("report=%q err=%v", report, err)
	}
	assertRecordedRAGUsage(t, *got)
}

// ストリームでは done イベントに使用量が付く。記録して、利用者へは転送しない。
func TestStreamRAGReport_RecordsUsageFromDoneEvent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"chunk\",\"text\":\"前半\"}\n\n" +
			"data: {\"type\":\"done\",\"usage\":" + ragUsageJSON + "}\n\n"))
	}))
	defer srv.Close()
	t.Setenv("RAG_REVIEW_URL", srv.URL)
	s, got := newUsageRecordingService()
	rec := httptest.NewRecorder()

	report := s.streamRAGReport(context.Background(), rec, "本文", "テスト社", "", "", 0)

	if report != "前半" {
		t.Fatalf("report = %q", report)
	}
	assertRecordedRAGUsage(t, *got)
	if body := rec.Body.String(); strings.Contains(body, "usage") || strings.Contains(body, "done") {
		t.Fatalf("使用量（done）を利用者へ転送している:\n%s", body)
	}
}

// 使用量を返さない（古い）RAG でも、レビューは今までどおり動き、何も記録しない。
func TestFetchRAGReport_WithoutUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"report":"レポート"}`))
	}))
	defer srv.Close()
	t.Setenv("RAG_REVIEW_URL", srv.URL)
	s, got := newUsageRecordingService()

	if report, err := s.fetchRAGReport(context.Background(), "本文", "テスト社", "", "", 0); err != nil || report != "レポート" {
		t.Fatalf("report=%q err=%v", report, err)
	}
	if len(*got) != 0 {
		t.Fatalf("使用量が無いのに記録した: %+v", *got)
	}
}

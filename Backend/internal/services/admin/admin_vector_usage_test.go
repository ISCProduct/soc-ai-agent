package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"Backend/internal/openai"
	"Backend/internal/usagectx"
)

type recordedRAGUsage struct {
	feature string
	usage   openai.RAGUsage
}

type ragUsageRecorder struct{ got []recordedRAGUsage }

func (r *ragUsageRecorder) ReportRAGUsage(ctx context.Context, u openai.RAGUsage, _ time.Duration) {
	r.got = append(r.got, recordedRAGUsage{feature: usagectx.Feature(ctx), usage: u})
}

// 再埋め込みの Web Search・要約の使用量を記録し、管理画面へ返す本文からは取り除く（SOCAIAGENT-555）。
func TestReembed_RecordsAndStripsUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","company":"テスト社","deleted":1,"collections":{},"refreshed":true,` +
			`"usage":{"model":"gpt-4o-mini","prompt_tokens":60000,"completion_tokens":1600,"calls":6,"web_search_calls":4}}`))
	}))
	defer srv.Close()
	rec := &ragUsageRecorder{}
	s := &AdminVectorService{ragBaseURL: srv.URL, httpClient: srv.Client()}
	s.SetUsageReporter(rec)

	res, err := s.Reembed(context.Background(), []byte(`{"company_name":"テスト社","refresh":true}`))
	if err != nil {
		t.Fatal(err)
	}

	payload, ok := res.Payload.(map[string]any)
	if !ok {
		t.Fatalf("payload = %#v", res.Payload)
	}
	if _, has := payload["usage"]; has {
		t.Fatal("usage を管理画面へ返している")
	}
	if payload["status"] != "ok" {
		t.Fatalf("本文の他の項目が壊れた: %#v", payload)
	}
	if len(rec.got) != 1 || rec.got[0].feature != usagectx.FeatureCompanyVectorReembed ||
		rec.got[0].usage.PromptTokens != 60000 || rec.got[0].usage.WebSearchCalls != 4 {
		t.Fatalf("記録 = %+v", rec.got)
	}
}

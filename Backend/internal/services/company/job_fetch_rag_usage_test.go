package company

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"Backend/internal/openai"
	"Backend/internal/usagectx"
)

// SOCAIAGENT-1082: 企業情報の RAG 登録（埋め込み）の使用量を機能名付きで記録する。
func TestPushContextToRAG_RecordsUsage(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		body      string
		wantCalls int
	}{
		{"usage があれば記録する", http.StatusOK, `{"status":"ok","usage":{"model":"text-embedding-3-small","prompt_tokens":120,"calls":1}}`, 1},
		{"usage が無い（古い RAG）なら記録しない", http.StatusOK, `{"status":"ok"}`, 0},
		{"失敗の応答は記録しない", http.StatusInternalServerError, `{"usage":{"model":"x","prompt_tokens":1,"calls":1}}`, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(c.body))
			}))
			defer srv.Close()
			t.Setenv("RAG_REVIEW_URL", srv.URL)

			var got []openai.Usage
			s := &JobFetchService{openaiClient: &openai.Client{OnUsage: func(u openai.Usage) { got = append(got, u) }}}
			s.pushContextToRAG("req-1", "架空電機", "jobs", "合成の求人本文")

			if len(got) != c.wantCalls {
				t.Fatalf("記録 = %d 件, want %d", len(got), c.wantCalls)
			}
			if c.wantCalls > 0 && (got[0].Feature != usagectx.FeatureCompanyContextEmbed || got[0].PromptTokens != 120) {
				t.Fatalf("記録 = %+v", got[0])
			}
		})
	}
}

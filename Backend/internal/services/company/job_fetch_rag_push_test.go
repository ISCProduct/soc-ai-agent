package company

import (
	"bytes"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// SOCAIAGENT-966: 求人・人物像の RAG 登録で、RAG が 2xx 以外を返したら失敗としてログに出す。
func TestPushContextToRAG_ステータスで成否をログに出す(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		want    string
		notWant string
	}{
		{"200 は成功", http.StatusOK, "rag push ok", "rag push failed"},
		{"201 も成功", http.StatusCreated, "rag push ok", "rag push failed"},
		{"500 は失敗", http.StatusInternalServerError, "rag push failed", "rag push ok"},
		{"401 は失敗", http.StatusUnauthorized, "rag push failed", "rag push ok"},
		{"422 は失敗", http.StatusUnprocessableEntity, "rag push failed", "rag push ok"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var gotPath string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(`{"detail":"社外秘の求人本文"}`))
			}))
			defer srv.Close()
			t.Setenv("RAG_REVIEW_URL", srv.URL)

			var buf bytes.Buffer
			prev := log.Writer()
			log.SetOutput(&buf)
			defer log.SetOutput(prev)

			(&JobFetchService{}).pushContextToRAG("req-1", "架空電機", "jobs", "求人の本文")

			out := buf.String()
			if gotPath != "/company/context" {
				t.Fatalf("送り先 = %q", gotPath)
			}
			if !strings.Contains(out, c.want) || strings.Contains(out, c.notWant) {
				t.Fatalf("ログ = %q, want %q を含み %q を含まない", out, c.want, c.notWant)
			}
			if !strings.Contains(out, fmt.Sprintf("status=%d", c.status)) {
				t.Fatalf("ステータスがログに無い: %q", out)
			}
			if strings.Contains(out, "社外秘") {
				t.Fatalf("RAG の応答の本文をログに出している: %q", out)
			}
		})
	}
}

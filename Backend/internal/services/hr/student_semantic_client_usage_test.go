package hr

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"Backend/internal/openai"
	"Backend/internal/usagectx"
)

// SOCAIAGENT-1082: 学生検索の登録・検索の埋め込みの使用量を機能名付きで記録する。
func TestStudentSemanticClient_RecordsUsage(t *testing.T) {
	const usage = `"usage":{"model":"text-embedding-3-small","prompt_tokens":8,"calls":1}`
	cases := []struct {
		name        string
		body        string
		call        func(c *StudentSemanticClient) error
		wantFeature string
		wantCalls   int
	}{
		{"検索", `{"hits":[{"user_id":1,"score":0.9}],` + usage + `}`, func(c *StudentSemanticClient) error {
			ids, err := c.Query(context.Background(), "合成の検索文", 10)
			if err == nil && len(ids) != 1 {
				t.Fatalf("ids = %v", ids)
			}
			return err
		}, usagectx.FeatureStudentSearch, 1},
		{"登録", `{"status":"ok",` + usage + `}`, func(c *StudentSemanticClient) error {
			return c.Index(context.Background(), 1, "合成のプロフィール")
		}, usagectx.FeatureStudentIndex, 1},
		{"usage が無い（古い RAG）なら記録しない", `{"hits":[]}`, func(c *StudentSemanticClient) error {
			_, err := c.Query(context.Background(), "合成の検索文", 10)
			return err
		}, "", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			t.Setenv("RAG_REVIEW_URL", srv.URL)

			var got []openai.Usage
			c := NewStudentSemanticClient()
			c.SetUsageReporter(&openai.Client{OnUsage: func(u openai.Usage) { got = append(got, u) }})
			if err := tc.call(c); err != nil {
				t.Fatal(err)
			}
			if len(got) != tc.wantCalls {
				t.Fatalf("記録 = %d 件, want %d", len(got), tc.wantCalls)
			}
			if tc.wantCalls > 0 && got[0].Feature != tc.wantFeature {
				t.Fatalf("機能名 = %q, want %q", got[0].Feature, tc.wantFeature)
			}
		})
	}
}

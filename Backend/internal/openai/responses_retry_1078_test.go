package openai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// SOCAIAGENT-1078: 空応答・出力上限の判定を番兵にしても、再試行の順序（形式と上限の付け替え）が従来どおりであること。
// 1・2回目は上限以外の空応答、3回目は上限到達、4回目で本文が返る。
func TestResponses_空応答と上限到達の再試行順(t *testing.T) {
	type call struct {
		MaxOutputTokens int
		Format          string // text を送らなければ空
	}
	bodies := []string{
		`{"output":[],"incomplete_details":{"reason":"content_filter"}}`,
		`{"output":[],"incomplete_details":{"reason":"content_filter"}}`,
		`{"output":[],"incomplete_details":{"reason":"max_output_tokens"}}`,
		`{"output_text":"ok"}`,
	}
	for _, tt := range []struct {
		name string
		run  func(cli *Client) (string, error)
		want []call
	}{
		{"Responses", func(cli *Client) (string, error) {
			return cli.Responses(context.Background(), "質問")
		}, []call{{600, "text"}, {600, ""}, {1200, ""}, {1200, "text"}}},
		{"ResponsesWithTemperature", func(cli *Client) (string, error) {
			return cli.ResponsesWithTemperature(context.Background(), "system", "user", 0.2)
		}, []call{{100, "text"}, {100, ""}, {200, ""}, {200, "text"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var got []call
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					MaxOutputTokens int `json:"max_output_tokens"`
					Text            *struct {
						Format struct {
							Type string `json:"type"`
						} `json:"format"`
					} `json:"text"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Errorf("リクエストの解析に失敗: %v", err)
				}
				c := call{MaxOutputTokens: req.MaxOutputTokens}
				if req.Text != nil {
					c.Format = req.Text.Format.Type
				}
				got = append(got, c)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(bodies[min(len(got), len(bodies))-1]))
			}))
			t.Cleanup(srv.Close)

			out, err := tt.run(NewWithBaseURL(srv.URL, "gpt-4o-mini"))
			if err != nil || out != "ok" {
				t.Fatalf("out = %q, err = %v", out, err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("呼び出し = %+v, want %+v", got, tt.want)
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Errorf("%d回目 = %+v, want %+v", i+1, got[i], tt.want[i])
				}
			}
		})
	}
}

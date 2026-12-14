package companyfetch_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"Backend/internal/companyfetch"
	"Backend/internal/openai"
	"Backend/internal/usagectx"
)

// SOCAIAGENT-894: 企業検索の Web 検索とスキーマ指定の抽出・パースは、AI 費用の記録で
// feature=unknown にならず、company_search / company_parse になる。呼び出し元が付けた機能名は保つ。
// 本番と同じ openai.Client（偽の OpenAI サーバー）と既定の検索 Provider を通し、OnUsage に届く機能名を見る

// fakeOpenAI は Responses（Web 検索）と Chat Completions（抽出・パース）の両方に、使用量つきで答える
func fakeOpenAI(t *testing.T) *openai.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/responses":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"output_text": `{"name":"架空電機"}`,
				"usage":       map[string]any{"input_tokens": 10, "output_tokens": 5},
			})
		case "/chat/completions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":      "chatcmpl-1",
				"object":  "chat.completion",
				"choices": []map[string]any{{"index": 0, "message": map[string]any{"role": "assistant", "content": `{"name":"架空電機"}`}, "finish_reason": "stop"}},
				"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return openai.NewWithBaseURL(srv.URL, "gpt-4o-mini")
}

var nameSchema = &openai.ResponseSchema{
	Name:   "company",
	Schema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"}},"required":["name"],"additionalProperties":false}`),
}

func TestLLM_RecordsCompanyFeatures(t *testing.T) {
	callers := []struct {
		name string
		ctx  context.Context
		// wantSearch・wantParse は、機能名が無いときに付く値か、呼び出し元の値
		wantSearch string
		wantParse  string
	}{
		{name: "機能名が無いとき", ctx: context.Background(), wantSearch: usagectx.FeatureCompanySearch, wantParse: usagectx.FeatureCompanyParse},
		{name: "呼び出し元が付けたとき", ctx: usagectx.WithFeature(context.Background(), usagectx.FeatureCompanyCrawl), wantSearch: usagectx.FeatureCompanyCrawl, wantParse: usagectx.FeatureCompanyCrawl},
	}
	for _, c := range callers {
		t.Run(c.name, func(t *testing.T) {
			t.Run("SearchLiteJSON は company_search", func(t *testing.T) {
				client := fakeOpenAI(t)
				var got []string
				client.OnUsage = func(u openai.Usage) { got = append(got, u.Feature) }
				llm := companyfetch.NewLLM(client)
				llm.Search = nil // 既定（本番と同じ OpenAI の検索 Provider）を使う
				if _, _, err := llm.SearchLiteJSON(c.ctx, "架空電機", 100); err != nil {
					t.Fatal(err)
				}
				if len(got) != 1 || got[0] != c.wantSearch {
					t.Fatalf("記録された機能名 = %v, want [%s]", got, c.wantSearch)
				}
			})

			t.Run("ExtractJSONWithSchema は company_parse", func(t *testing.T) {
				client := fakeOpenAI(t)
				var got []string
				client.OnUsage = func(u openai.Usage) { got = append(got, u.Feature) }
				if _, _, err := companyfetch.NewLLM(client).ExtractJSONWithSchema(c.ctx, "system", "user", 100, nameSchema); err != nil {
					t.Fatal(err)
				}
				if len(got) != 1 || got[0] != c.wantParse {
					t.Fatalf("記録された機能名 = %v, want [%s]", got, c.wantParse)
				}
			})

			// スキーマ無しも、スキーマ付きと同じく呼び出し元の機能名を保つ（#3063 のレビュー）
			t.Run("ExtractJSON は company_parse", func(t *testing.T) {
				client := fakeOpenAI(t)
				var got []string
				client.OnUsage = func(u openai.Usage) { got = append(got, u.Feature) }
				if _, _, err := companyfetch.NewLLM(client).ExtractJSON(c.ctx, "system", "user", 100); err != nil {
					t.Fatal(err)
				}
				if len(got) != 1 || got[0] != c.wantParse {
					t.Fatalf("記録された機能名 = %v, want [%s]", got, c.wantParse)
				}
			})

			t.Run("SearchLiteThenParse は検索が company_search、パースが company_parse", func(t *testing.T) {
				client := fakeOpenAI(t)
				var got []string
				client.OnUsage = func(u openai.Usage) { got = append(got, u.Feature) }
				llm := companyfetch.NewLLM(client)
				llm.Search = nil
				if _, _, err := llm.SearchLiteThenParse(c.ctx, "架空電機", "system", "prefix", 100); err != nil {
					t.Fatal(err)
				}
				if len(got) != 2 || got[0] != c.wantSearch || got[1] != c.wantParse {
					t.Fatalf("記録された機能名 = %v, want [%s %s]", got, c.wantSearch, c.wantParse)
				}
			})

			t.Run("SearchLiteThenParseWithSchema は検索が company_search、パースが company_parse", func(t *testing.T) {
				client := fakeOpenAI(t)
				var got []string
				client.OnUsage = func(u openai.Usage) { got = append(got, u.Feature) }
				llm := companyfetch.NewLLM(client)
				llm.Search = nil
				if _, _, err := llm.SearchLiteThenParseWithSchema(c.ctx, "架空電機", "system", "prefix", 100, nameSchema); err != nil {
					t.Fatal(err)
				}
				if len(got) != 2 || got[0] != c.wantSearch || got[1] != c.wantParse {
					t.Fatalf("記録された機能名 = %v, want [%s %s]", got, c.wantSearch, c.wantParse)
				}
			})
		})
	}
}

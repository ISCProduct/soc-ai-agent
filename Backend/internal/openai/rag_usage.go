package openai

import (
	"context"
	"time"
)

// RAGUsage は RAG が返すトークン使用量（公開APIへは出さない / #1533）。
// ES 添削（/es/review）のほか、職務経歴書レビュー・再埋め込みも同じ形で返す（SOCAIAGENT-555）。
type RAGUsage struct {
	Model            string `json:"model"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	Calls            int    `json:"calls"`
	// WebSearchCalls は web_search ツールの呼び出し回数（トークンとは別に1回ごとに課金される。SOCAIAGENT-555）
	WebSearchCalls int `json:"web_search_calls"`
	// PromptVersion は RAG が使ったプロンプトの版（例: es_review_v6）。古い RAG は返さないので空がありうる（SOCAIAGENT-661）
	PromptVersion string `json:"prompt_version"`
	// ByModel はモデルごとの内訳（SOCAIAGENT-559）。評価と改善文でモデルが違い、単価も違うので、
	// あればモデルごとに記録する。無ければ（古い RAG）上の合計を Model で記録する。
	ByModel []RAGModelUsage `json:"by_model"`
}

// RAGModelUsage は RAGUsage のモデルごとの内訳。
type RAGModelUsage struct {
	Model            string `json:"model"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	Calls            int    `json:"calls"`
	WebSearchCalls   int    `json:"web_search_calls"`
}

// ReportRAGUsage は RAG の使用量を api_call_logs へ記録する。機能名・実行主体・プロンプトの版は ctx から取る。
//
// モデルごとに記録する。応答時間は1リクエスト分なので、合計が重ならないよう、記録する行に
// トークン数の割合で按分する。内訳が無い（古い RAG）か、内訳から1行も記録できなかったときは、
// 合計を記録する（使用量を捨てない）。Calls が 0 なら何も記録しない。
func (cli *Client) ReportRAGUsage(ctx context.Context, usage RAGUsage, latency time.Duration) {
	if usage.Calls <= 0 {
		return
	}
	rows := make([]RAGModelUsage, 0, len(usage.ByModel))
	for _, m := range usage.ByModel {
		if m.Calls > 0 {
			rows = append(rows, m)
		}
	}
	for i, share := range SplitRAGLatency(latency, rows) {
		m := rows[i]
		cli.ReportProxyUsage(ctx, ProxyUsage{
			Model:            m.Model,
			PromptTokens:     m.PromptTokens,
			CompletionTokens: m.CompletionTokens,
			WebSearchCalls:   m.WebSearchCalls,
			Latency:          share,
		})
	}
	if len(rows) == 0 {
		cli.ReportProxyUsage(ctx, ProxyUsage{
			Model:            usage.Model,
			PromptTokens:     usage.PromptTokens,
			CompletionTokens: usage.CompletionTokens,
			WebSearchCalls:   usage.WebSearchCalls,
			Latency:          latency,
		})
	}
}

// SplitRAGLatency は1リクエストの応答時間を、行ごとのトークン数（入力＋出力）の割合で按分する。
// 合計は latency と一致させる（端数は最後の行に寄せる）。トークンが全部 0 なら呼び出し回数で、
// それも 0 なら均等に分ける。
func SplitRAGLatency(latency time.Duration, rows []RAGModelUsage) []time.Duration {
	out := make([]time.Duration, len(rows))
	if len(rows) == 0 {
		return out
	}
	weights := make([]int64, len(rows))
	var total int64
	for i, r := range rows {
		weights[i] = int64(r.PromptTokens + r.CompletionTokens)
		total += weights[i]
	}
	if total == 0 {
		for i, r := range rows {
			weights[i] = int64(max(r.Calls, 1))
			total += weights[i]
		}
	}
	var used time.Duration
	for i := range rows {
		if i == len(rows)-1 {
			out[i] = latency - used
			break
		}
		out[i] = time.Duration(int64(latency) * weights[i] / total)
		used += out[i]
	}
	return out
}

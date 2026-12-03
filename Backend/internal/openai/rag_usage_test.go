package openai

import (
	"context"
	"testing"
	"time"

	"Backend/internal/usagectx"
)

// RAG の使用量は、モデルごとに（Web Search の回数も）記録し、内訳が無ければ合計を記録する（SOCAIAGENT-555）。
func TestReportRAGUsage(t *testing.T) {
	tests := []struct {
		name  string
		usage RAGUsage
		want  []Usage
	}{
		{
			name: "内訳ごとに記録し、応答時間はトークン数で按分する",
			usage: RAGUsage{Calls: 4, ByModel: []RAGModelUsage{
				{Model: "gpt-4o-mini", PromptTokens: 30000, CompletionTokens: 1000, Calls: 3, WebSearchCalls: 3},
				{Model: "gpt-4.1-mini", PromptTokens: 0, CompletionTokens: 0, Calls: 0}, // 呼んでいない行は記録しない
				{Model: "gpt-4.1", PromptTokens: 31000, CompletionTokens: 0, Calls: 1},
			}},
			want: []Usage{
				{Model: "gpt-4o-mini", PromptTokens: 30000, CompletionTokens: 1000, WebSearchCalls: 3, LatencyMs: 500},
				{Model: "gpt-4.1", PromptTokens: 31000, WebSearchCalls: 0, LatencyMs: 500},
			},
		},
		{
			name:  "内訳が無い（古い RAG）なら合計を記録する",
			usage: RAGUsage{Model: "gpt-4o-mini", PromptTokens: 10, CompletionTokens: 5, Calls: 2, WebSearchCalls: 1},
			want:  []Usage{{Model: "gpt-4o-mini", PromptTokens: 10, CompletionTokens: 5, WebSearchCalls: 1, LatencyMs: 1000}},
		},
		{
			name:  "呼び出しが無ければ記録しない",
			usage: RAGUsage{Model: "gpt-4o-mini", PromptTokens: 10},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []Usage
			cli := &Client{OnUsage: func(u Usage) { got = append(got, u) }}
			ctx := usagectx.WithFeature(context.Background(), usagectx.FeatureResumeReview)

			cli.ReportRAGUsage(ctx, tt.usage, time.Second)

			if len(got) != len(tt.want) {
				t.Fatalf("記録した行の数 = %d, want %d: %+v", len(got), len(tt.want), got)
			}
			for i, w := range tt.want {
				g := got[i]
				if g.Model != w.Model || g.PromptTokens != w.PromptTokens || g.CompletionTokens != w.CompletionTokens ||
					g.WebSearchCalls != w.WebSearchCalls || g.LatencyMs != w.LatencyMs {
					t.Errorf("行%d = %+v, want %+v", i, g, w)
				}
				if g.Feature != usagectx.FeatureResumeReview || g.Provider != providerOpenAI {
					t.Errorf("行%d の機能名・提供元 = %q / %q", i, g.Feature, g.Provider)
				}
			}
		})
	}
}

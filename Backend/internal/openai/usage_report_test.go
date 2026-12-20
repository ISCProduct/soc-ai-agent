package openai

import (
	"context"
	"testing"
	"time"

	"Backend/internal/usagectx"
)

// TestReportUsageFillsAttribution は記録層が context から配賦軸を埋めることを検証する（#1294）。
// ここが埋まらないと api_call_logs は機能別・組織別に割れない。
func TestReportUsageFillsAttribution(t *testing.T) {
	tests := []struct {
		name        string
		ctx         context.Context
		report      usageReport
		wantFeature string
		wantPrompt  usagectx.PromptVersion
		wantUser    bool
		wantOrg     bool
		wantLatency int
		wantCache   bool
	}{
		{
			name: "機能名と主体が載る",
			ctx: usagectx.WithActor(
				usagectx.WithPromptVersion(
					usagectx.WithFeature(context.Background(), usagectx.FeatureESReview),
					"matching_reason", "v3",
				), 42, 7,
			),
			report:      usageReport{provider: "openai", model: "gpt-4o", promptTokens: 10, completionTokens: 5, latency: 1500 * time.Millisecond},
			wantFeature: usagectx.FeatureESReview,
			wantPrompt:  usagectx.PromptVersion{Stage: "matching_reason", Version: "v3"},
			wantUser:    true,
			wantOrg:     true,
			wantLatency: 1500,
		},
		{
			name:        "機能名が無ければunknown(計測漏れの指標)",
			ctx:         context.Background(),
			report:      usageReport{provider: "local", model: "llama"},
			wantFeature: usagectx.FeatureUnknown,
		},
		{
			name:        "バッチ経路は主体なしで記録する",
			ctx:         usagectx.WithFeature(context.Background(), usagectx.FeatureCompanyCrawl),
			report:      usageReport{provider: "openai", model: "gpt-4o-mini", cacheHit: true},
			wantFeature: usagectx.FeatureCompanyCrawl,
			wantCache:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got Usage
			cli := &Client{OnUsage: func(u Usage) { got = u }}

			cli.reportUsage(tt.ctx, tt.report)

			if got.Feature != tt.wantFeature {
				t.Errorf("Feature=%q, 期待=%q", got.Feature, tt.wantFeature)
			}
			if got.PromptStage != tt.wantPrompt.Stage || got.PromptVersion != tt.wantPrompt.Version {
				t.Errorf("PromptVersion=(%q,%q), 期待=%+v", got.PromptStage, got.PromptVersion, tt.wantPrompt)
			}
			if (got.UserID != nil) != tt.wantUser {
				t.Errorf("UserID=%v, 主体の期待=%v", got.UserID, tt.wantUser)
			}
			if (got.OrganizationID != nil) != tt.wantOrg {
				t.Errorf("OrganizationID=%v, 配賦先の期待=%v", got.OrganizationID, tt.wantOrg)
			}
			if got.LatencyMs != tt.wantLatency {
				t.Errorf("LatencyMs=%d, 期待=%d", got.LatencyMs, tt.wantLatency)
			}
			if got.CacheHit != tt.wantCache {
				t.Errorf("CacheHit=%v, 期待=%v", got.CacheHit, tt.wantCache)
			}
			if got.Model != tt.report.model {
				t.Errorf("Model=%q, 期待=%q", got.Model, tt.report.model)
			}
		})
	}
}

// 音声と RAG の経路も reportUsage と同じくプロンプト版を記録することを検証する（#1778）。
func TestReportUsageVariantsFillPromptVersion(t *testing.T) {
	ctx := usagectx.WithPromptVersion(context.Background(), "score_evaluation", "score-t1")

	tests := []struct {
		name   string
		report func(*Client)
	}{
		{name: "ReportAudioUsage", report: func(cli *Client) { cli.ReportAudioUsage(ctx, AudioUsage{Model: "stt"}) }},
		{name: "ReportProxyUsage", report: func(cli *Client) { cli.ReportProxyUsage(ctx, ProxyUsage{Model: "rag"}) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got Usage
			tt.report(&Client{OnUsage: func(u Usage) { got = u }})

			if got.PromptStage != "score_evaluation" || got.PromptVersion != "score-t1" {
				t.Fatalf("PromptVersion=(%q,%q), want (score_evaluation,score-t1)", got.PromptStage, got.PromptVersion)
			}
		})
	}
}

// 音声の利用量は、OpenAI 以外で読み上げた行（Amazon Polly）だけ提供元を上書きする（SOCAIAGENT-999）。
// 上書きしなければ今までどおり音声の Provider を記録する。
func TestReportAudioUsage_Provider(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		want     string
	}{
		{name: "未指定なら音声の Provider", provider: "", want: "openai"},
		{name: "指定すればそれを記録", provider: "aws-polly", want: "aws-polly"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got Usage
			cli := &Client{audioProvider: "openai", OnUsage: func(u Usage) { got = u }}
			cli.ReportAudioUsage(context.Background(), AudioUsage{Model: "m", Characters: 3, Provider: tt.provider})
			if got.Provider != tt.want {
				t.Fatalf("Provider=%q, want %q", got.Provider, tt.want)
			}
		})
	}
}

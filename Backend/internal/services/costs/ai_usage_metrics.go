package costs

import (
	"context"

	"Backend/internal/models"

	"github.com/getsentry/sentry-go"
	"github.com/getsentry/sentry-go/attribute"
)

// recordAIUsageMetrics は AI 呼び出し1回分を Sentry のメトリクスへ送る（SOCAIAGENT-1022）。
// api_call_logs は DB にしか無く、Sentry の画面で機能別の件数・費用・応答時間を追えないため。
// Sentry 未初期化なら NewMeter は何もしない Meter を返す。利用者・組織の ID は属性に入れない。
func recordAIUsageMetrics(ctx context.Context, e *models.APICallLog) {
	m := sentry.NewMeter(ctx)
	attrs := sentry.WithAttributes(
		attribute.String("feature", e.Feature),
		attribute.String("prompt_stage", e.PromptStage),
		attribute.String("model", e.Model),
		attribute.String("provider", e.Provider),
		attribute.Bool("via_fallback", e.ViaFallback),
		attribute.Bool("cache_hit", e.CacheHit),
	)
	m.Count("ai.calls", 1, attrs)
	m.Distribution("ai.cost_usd", e.CostUSD, attrs)
	// 音声（秒・文字数で課金）とキャッシュ命中はトークンも応答時間も 0 なので、分布を歪めないよう送らない
	if e.TotalTokens > 0 {
		m.Distribution("ai.tokens", float64(e.TotalTokens), attrs)
	}
	if e.LatencyMs > 0 {
		m.Distribution("ai.latency", float64(e.LatencyMs), sentry.WithUnit(sentry.UnitMillisecond), attrs)
	}
}

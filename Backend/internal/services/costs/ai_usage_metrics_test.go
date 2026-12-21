package costs

import (
	"context"
	"slices"
	"testing"

	"Backend/internal/models"

	"github.com/getsentry/sentry-go"
)

func TestRecordAIUsageMetrics(t *testing.T) {
	userID := uint(7)
	tests := []struct {
		name      string
		entry     models.APICallLog
		wantNames []string
	}{
		{
			name:      "トークンと応答時間がある呼び出しは4種類送る",
			entry:     models.APICallLog{Feature: "chat", Model: "gpt-4o-mini", TotalTokens: 120, CostUSD: 0.01, LatencyMs: 800, UserID: &userID},
			wantNames: []string{"ai.calls", "ai.cost_usd", "ai.tokens", "ai.latency"},
		},
		{
			name:      "トークンも応答時間も無ければ件数と費用だけ",
			entry:     models.APICallLog{Feature: "tts", Model: "tts-1", CostUSD: 0.002, UserID: &userID},
			wantNames: []string{"ai.calls", "ai.cost_usd"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []*sentry.Metric
			client, err := sentry.NewClient(sentry.ClientOptions{
				Dsn: "https://key@example.invalid/1",
				BeforeSendMetric: func(m *sentry.Metric) *sentry.Metric {
					got = append(got, m)
					return nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx := sentry.SetHubOnContext(context.Background(), sentry.NewHub(client, sentry.NewScope()))

			recordAIUsageMetrics(ctx, &tt.entry)

			names := make([]string, 0, len(got))
			for _, m := range got {
				names = append(names, m.Name)
				if m.Attributes["feature"].AsString() != tt.entry.Feature {
					t.Errorf("%s: feature=%q, want %q", m.Name, m.Attributes["feature"].AsString(), tt.entry.Feature)
				}
				if _, ok := m.Attributes["user.id"]; ok {
					t.Errorf("%s: 利用者 ID を属性に入れてはいけない", m.Name)
				}
				if m.Name == "ai.latency" && m.Unit != sentry.UnitMillisecond {
					t.Errorf("ai.latency unit=%q", m.Unit)
				}
			}
			if !slices.Equal(names, tt.wantNames) {
				t.Fatalf("names=%v, want %v", names, tt.wantNames)
			}
		})
	}
}

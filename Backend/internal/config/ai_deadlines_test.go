package config

import (
	"testing"
	"time"
)

// AI 呼び出しとバッチの期限の設定（SOCAIAGENT-656）。未設定・不正・0 以下は既定値（費用の上限は「上限なし」）。
func TestAIDeadlineSettings(t *testing.T) {
	durations := []struct {
		name string
		key  string
		get  func() time.Duration
		def  time.Duration
	}{
		{"面接レポート", "INTERVIEW_REPORT_TIMEOUT_SECONDS", InterviewReportTimeout, 10 * time.Minute},
		{"企業クロールの1社", "CRAWL_COMPANY_TIMEOUT_SECONDS", CrawlCompanyTimeout, 5 * time.Minute},
		{"SSE の無通信", "RESUME_RAG_STREAM_IDLE_SECONDS", ResumeRAGStreamIdleTimeout, 60 * time.Second},
		{"SSE 全体", "RESUME_RAG_STREAM_TIMEOUT_SECONDS", ResumeRAGStreamTimeout, 3 * time.Minute},
	}
	for _, d := range durations {
		for _, tt := range []struct {
			raw  string
			want time.Duration
		}{
			{"", d.def},
			{"abc", d.def},
			{"0", d.def},
			{"-5", d.def},
			{"90", 90 * time.Second},
		} {
			t.Run(d.name+"/"+tt.raw, func(t *testing.T) {
				t.Setenv(d.key, tt.raw)
				if got := d.get(); got != tt.want {
					t.Errorf("%s=%q: got %s, want %s", d.key, tt.raw, got, tt.want)
				}
			})
		}
	}

	for _, tt := range []struct {
		raw  string
		want float64
	}{
		{"", 0}, {"abc", 0}, {"0", 0}, {"-1", 0}, {"2.5", 2.5},
	} {
		t.Run("バッチの費用の上限/"+tt.raw, func(t *testing.T) {
			t.Setenv("CRAWL_BATCH_MAX_COST_USD", tt.raw)
			if got := CrawlBatchMaxCostUSD(); got != tt.want {
				t.Errorf("CRAWL_BATCH_MAX_COST_USD=%q: got %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}

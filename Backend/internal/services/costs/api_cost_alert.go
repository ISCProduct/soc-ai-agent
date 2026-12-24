package costs

import (
	"Backend/internal/config"
	"fmt"
	"log"
	"strings"
	"time"
)

// checkAndNotifyThreshold は当月（UTC）累計が閾値を超えたら Slack/Discord に通知する。
// 同一月は1回のみ。webhook 未設定時はログのみで落ちない。
func (s *APICostService) checkAndNotifyThreshold() {
	totalFn := s.totalCostFn
	if totalFn == nil {
		totalFn = s.GetCurrentMonthTotal
	}
	total, err := totalFn()
	if err != nil {
		return
	}
	s.NotifyIfMonthCostExceeded(total, time.Now().UTC().Format("2006-01"))
}

// NotifyIfMonthCostExceeded は閾値判定・月次デデュープ・通知送信を行う（テスト可能）。
// 通知を送った場合 true。
func (s *APICostService) NotifyIfMonthCostExceeded(total float64, monthID string) bool {
	// 「超過」は閾値より大きい場合のみ（ちょうど $40 では通知しない）
	if total <= s.alertThresholdUSD {
		return false
	}

	if !s.alerts.claim(monthID) {
		return false
	}

	subject := fmt.Sprintf("[SOC AI] OpenAI API月次コスト閾値超過 (%s)", monthID)
	body := fmt.Sprintf(
		"OpenAI API monthly cost exceeded threshold.\nmonth=%s\ntotal_usd=%.4f\nthreshold_usd=%.2f\n",
		monthID, total, s.alertThresholdUSD,
	)
	if breakdown := s.formatModelBreakdown(monthID); breakdown != "" {
		body += "models:\n" + breakdown
	}
	log.Printf("[APICost] ALERT %s", strings.ReplaceAll(body, "\n", " ")) // logpolicy:ok 利用料金のアラート本文で、個人情報を含まない

	text := subject + "\n" + body
	var d alertDelivery
	s.sendSlackAlert(text, &d)
	s.sendDiscordAlert(text, &d)
	if d.allFailed() {
		// 1つも届かなかったら印を外し、次の判定でもう一度送る（SOCAIAGENT-965）
		s.alerts.release(monthID)
		return false
	}
	return true
}

func (s *APICostService) formatModelBreakdown(monthID string) string {
	t, err := time.ParseInLocation("2006-01", monthID, time.UTC)
	if err != nil {
		return ""
	}
	since := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	fn := s.modelBreakdownFn
	if fn == nil {
		fn = s.GetModelBreakdown
	}
	rows, err := fn(since)
	if err != nil || len(rows) == 0 {
		return ""
	}
	const maxModels = 5
	var b strings.Builder
	for i, r := range rows {
		if i >= maxModels {
			fmt.Fprintf(&b, "  ... and %d more\n", len(rows)-maxModels)
			break
		}
		fmt.Fprintf(&b, "  - %s: $%.4f (%d calls)\n", r.Model, r.TotalCostUSD, r.CallCount)
	}
	return b.String()
}

func (s *APICostService) sendSlackAlert(text string, d *alertDelivery) {
	if s.notifySlackFn != nil {
		err := s.notifySlackFn(text)
		d.record(err)
		if err != nil {
			log.Printf("[APICost] slack alert failed: %v", err)
		}
		return
	}
	webhook := config.OpenAICostAlertSlackWebhookURL()
	if webhook == "" {
		return
	}
	err := postSlackAlert(webhook, text)
	d.record(err)
	if err != nil {
		log.Printf("[APICost] slack alert failed: %v", err)
	}
}

func (s *APICostService) sendDiscordAlert(content string, d *alertDelivery) {
	if s.notifyDiscordFn != nil {
		err := s.notifyDiscordFn(content)
		d.record(err)
		if err != nil {
			log.Printf("[APICost] discord alert failed: %v", err)
		}
		return
	}
	webhook := config.OpenAICostAlertDiscordWebhookURL()
	if webhook == "" {
		return
	}
	err := postDiscordAlert(webhook, content)
	d.record(err)
	if err != nil {
		log.Printf("[APICost] discord alert failed: %v", err)
	}
}

// AlertThresholdUSD は設定済みの月次アラート閾値を返す（テスト/管理用）。
func (s *APICostService) AlertThresholdUSD() float64 {
	return s.alertThresholdUSD
}

// SetAlertHooksForTest は単体テスト用に通知フックと閾値を差し替える。
func (s *APICostService) SetAlertHooksForTest(
	threshold float64,
	slackFn func(text string) error,
	discordFn func(content string) error,
) {
	s.alertThresholdUSD = threshold
	s.notifySlackFn = slackFn
	s.notifyDiscordFn = discordFn
	s.modelBreakdownFn = func(time.Time) ([]ModelCostSummary, error) {
		return nil, nil
	}
}

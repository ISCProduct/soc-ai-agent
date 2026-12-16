package costs

import (
	"Backend/internal/companyfetch"
	"Backend/internal/config"
	"Backend/internal/repositories"
	"Backend/internal/services/email"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

// CompanySearchBudgetStatus は管理画面向けの月次 Search 予算状況。
type CompanySearchBudgetStatus struct {
	Month     string `json:"month"`
	Count     int64  `json:"count"`
	Limit     int64  `json:"limit"`
	Remaining int64  `json:"remaining"`
	Enforce   bool   `json:"enforce"`
	Exceeded  bool   `json:"exceeded"`
}

// CompanySearchBudgetFeatures は企業 Search の月次予算（#587）で数える機能（SOCAIAGENT-992）。
//
// 予算の判定（AllowSearch）を通る呼び出しが記録する機能と揃える。判定を通るのに数えないと、上限を超えても
// 検索が止まらない。判定を通らない機能を数えると、その分だけ判定を通る検索が早く止まる。
//   - 企業情報・関連企業・求人・技術スタックの取得、実在確認、巡回（companyfetch の既定の機能名を含む）
//   - 企業研究 AI の材料の補充（company_research_ondemand_fill）
//
// 管理画面からのベクトルの取り直し（company_vector_reembed）は判定を通らないので入れない。
var CompanySearchBudgetFeatures = []string{
	usagectx.FeatureCompanySearch,
	usagectx.FeatureCompanyParse,
	usagectx.FeatureCompanyCrawl,
	usagectx.FeatureCompanyJobFetch,
	usagectx.FeatureCompanyResearchOnDemandFill,
}

// CompanySearchBudgetService は企業 FirstTouch / Write Search の月次上限とアラートを担当する。
type CompanySearchBudgetService struct {
	repo           *repositories.APICallLogRepository
	emailService   *email.EmailService
	limit          int64
	alertThreshold int64
	enforce        bool
	now            func() time.Time

	alerts monthlyAlertDedup // 同じ月は1回だけ通知する（SOCAIAGENT-965）
}

func NewCompanySearchBudgetService(repo *repositories.APICallLogRepository, emailService *email.EmailService) *CompanySearchBudgetService {
	limit := int64(shared.GetIntEnv("COMPANY_SEARCH_MONTHLY_LIMIT", 2000))
	if limit <= 0 {
		limit = 2000
	}
	alert := int64(shared.GetIntEnv("COMPANY_SEARCH_ALERT_THRESHOLD", int(limit)))
	if alert <= 0 {
		alert = limit
	}
	enforce := config.CompanySearchBudgetEnforce()
	return &CompanySearchBudgetService{
		alerts:         monthlyAlertDedup{kind: alertKindCompanySearch},
		repo:           repo,
		emailService:   emailService,
		limit:          limit,
		alertThreshold: alert,
		enforce:        enforce,
		now:            time.Now,
	}
}

// AllowSearch は月次予算内なら nil、超過かつ enforce 時は ErrSearchBudgetExceeded。
func (s *CompanySearchBudgetService) AllowSearch() error {
	if s == nil || s.repo == nil {
		return nil
	}
	status, err := s.Status()
	if err != nil {
		log.Printf("[CompanySearchBudget] status check failed: %v", err)
		return nil // 監視失敗で Write を止めない
	}
	if status.Count >= s.alertThreshold {
		s.notifyIfNeeded(status)
	}
	if s.enforce && status.Count >= s.limit {
		log.Printf("[CompanySearchBudget] DENY month=%s count=%d limit=%d", status.Month, status.Count, s.limit)
		return companyfetch.ErrSearchBudgetExceeded
	}
	return nil
}

// Status は当月の企業 Search 回数と残枠を返す。
func (s *CompanySearchBudgetService) Status() (CompanySearchBudgetStatus, error) {
	now := s.now().In(jst)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, jst)
	month := now.Format("2006-01")
	count, err := s.repo.CountSearchCallsSince(monthStart, CompanySearchBudgetFeatures)
	if err != nil {
		return CompanySearchBudgetStatus{}, err
	}
	remaining := s.limit - count
	if remaining < 0 {
		remaining = 0
	}
	return CompanySearchBudgetStatus{
		Month:     month,
		Count:     count,
		Limit:     s.limit,
		Remaining: remaining,
		Enforce:   s.enforce,
		Exceeded:  count >= s.limit,
	}, nil
}

func (s *CompanySearchBudgetService) notifyIfNeeded(status CompanySearchBudgetStatus) {
	if !s.alerts.claim(status.Month) {
		return
	}

	subject := fmt.Sprintf("[SOC AI] 企業Search月次予算閾値超過 (%s)", status.Month)
	body := fmt.Sprintf(
		"Company Search monthly budget threshold exceeded.\nmonth=%s\ncount=%d\nlimit=%d\nalert_threshold=%d\nenforce=%v\n",
		status.Month, status.Count, s.limit, s.alertThreshold, s.enforce,
	)
	log.Printf("[CompanySearchBudget] ALERT %s", strings.ReplaceAll(body, "\n", " ")) // logpolicy:ok 企業検索の予算アラート本文で、個人情報を含まない

	var d alertDelivery
	if webhook := config.CompanySearchAlertSlackWebhookURL(); webhook != "" {
		err := postCompanySearchSlackAlert(webhook, subject+"\n"+body)
		d.record(err)
		if err != nil {
			log.Printf("[CompanySearchBudget] slack alert failed: %v", err)
		}
	} else if webhook := config.RealtimeAlertSlackWebhookURL(); webhook != "" {
		err := postCompanySearchSlackAlert(webhook, subject+"\n"+body)
		d.record(err)
		if err != nil {
			log.Printf("[CompanySearchBudget] slack alert (realtime webhook) failed: %v", err)
		}
	}

	if s.emailService != nil {
		recipients := parseEmailsEnv("COMPANY_SEARCH_ALERT_EMAILS")
		if len(recipients) == 0 {
			recipients = parseEmailsEnv("REALTIME_ALERT_EMAILS")
		}
		if len(recipients) > 0 {
			err := s.emailService.SendSystemAlertEmail(recipients, subject, body)
			d.record(err)
			if err != nil {
				log.Printf("[CompanySearchBudget] email alert failed: %v", err)
			}
		}
	}

	if webhook := config.CompanySearchAlertDiscordWebhookURL(); webhook != "" {
		err := postCompanySearchDiscordAlert(webhook, subject+"\n"+body)
		d.record(err)
		if err != nil {
			log.Printf("[CompanySearchBudget] discord alert failed: %v", err)
		}
	} else if webhook := config.OpenAICostAlertDiscordWebhookURL(); webhook != "" {
		err := postCompanySearchDiscordAlert(webhook, subject+"\n"+body)
		d.record(err)
		if err != nil {
			log.Printf("[CompanySearchBudget] discord alert (openai cost webhook) failed: %v", err)
		}
	}
	if d.allFailed() {
		// 1つも届かなかったら印を外し、次の判定でもう一度送る（SOCAIAGENT-965）
		s.alerts.release(status.Month)
	}
}

func postCompanySearchSlackAlert(webhookURL, text string) error {
	payload := map[string]string{"text": text}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, webhookURL, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("slack webhook status=%d", resp.StatusCode)
	}
	return nil
}

func postCompanySearchDiscordAlert(webhookURL, text string) error {
	// Discord Incoming Webhook: content 最大 2000 文字
	if len(text) > 1900 {
		text = text[:1900] + "…"
	}
	payload := map[string]string{"content": text}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, webhookURL, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("discord webhook status=%d", resp.StatusCode)
	}
	return nil
}

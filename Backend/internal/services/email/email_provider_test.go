package email

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"Backend/internal/models"
	"Backend/internal/services/analysis"
)

func TestResolveEmailProvider_AutoSelection(t *testing.T) {
	t.Setenv("EMAIL_PROVIDER", "")
	t.Setenv("EMAIL_FROM", "from@example.com")
	t.Setenv("RESEND_API_KEY", "")
	t.Setenv("SMTP_HOST", "")
	t.Setenv("SMTP_FROM", "")
	t.Setenv("RESEND_FROM", "")

	svc := NewEmailService()
	if got := svc.Provider(); got != "log" {
		t.Fatalf("expected log, got %s", got)
	}

	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_FROM", "smtp@example.com")
	svc = NewEmailService()
	if got := svc.Provider(); got != "smtp" {
		t.Fatalf("expected smtp, got %s", got)
	}

	t.Setenv("RESEND_API_KEY", "re_test_key")
	t.Setenv("EMAIL_FROM", "resend@example.com")
	svc = NewEmailService()
	if got := svc.Provider(); got != "resend" {
		t.Fatalf("expected resend, got %s", got)
	}

	t.Setenv("EMAIL_PROVIDER", "log")
	svc = NewEmailService()
	if got := svc.Provider(); got != "log" {
		t.Fatalf("explicit log expected, got %s", got)
	}
}

func TestEmailService_SendRegistrationEmail_UsesTransport(t *testing.T) {
	rec := &recordingMailTransport{}
	svc := &EmailService{
		provider:  "recording",
		from:      "noreply@example.com",
		transport: rec,
	}
	t.Setenv("APP_URL", "http://localhost:3000")

	if err := svc.SendRegistrationEmail("user@example.com", "tok123"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rec.messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(rec.messages))
	}
	msg := rec.messages[0]
	if msg.Subject != "会員登録の確認" {
		t.Errorf("subject = %q", msg.Subject)
	}
	if len(msg.To) != 1 || msg.To[0] != "user@example.com" {
		t.Errorf("to = %#v", msg.To)
	}
	if !strings.Contains(msg.HTML, "/register/confirm?token=tok123") {
		t.Errorf("html missing confirm link: %s", msg.HTML)
	}
	if msg.From != "noreply@example.com" {
		t.Errorf("from = %q", msg.From)
	}
}

func TestEmailService_SendSystemAlertEmail_TextBody(t *testing.T) {
	rec := &recordingMailTransport{}
	svc := &EmailService{provider: "recording", from: "ops@example.com", transport: rec}
	if err := svc.SendSystemAlertEmail([]string{"a@example.com", "b@example.com"}, "alert", "budget exceeded"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rec.messages) != 1 {
		t.Fatalf("expected 1 message")
	}
	if rec.messages[0].Text != "budget exceeded" {
		t.Errorf("text = %q", rec.messages[0].Text)
	}
	if rec.messages[0].HTML != "" {
		t.Errorf("html should be empty for alert")
	}
}

func TestEmailService_SendAnalysisReport_HTML(t *testing.T) {
	rec := &recordingMailTransport{}
	svc := &EmailService{provider: "recording", from: "noreply@example.com", transport: rec}
	user := &models.User{Name: "太郎", Email: "taro@example.com"}
	summary := &analysis.AnalysisSummary{
		Scores:   analysis.AnalysisScores{JobScore: 0.8, InterestScore: 0.7, AptitudeScore: 0.6, FutureScore: 0.5},
		Progress: analysis.AnalysisProgress{Job: 0.8, Interest: 0.7, Aptitude: 0.6, Future: 0.5},
	}
	if err := svc.SendAnalysisReport(user, summary, nil, "sess-1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rec.messages) != 1 || !strings.Contains(rec.messages[0].HTML, "AI就活分析レポート") {
		t.Fatalf("unexpected message: %#v", rec.messages)
	}
}

func TestNewEmailService_ResendWithoutKeyFallsBackToLog(t *testing.T) {
	t.Setenv("EMAIL_PROVIDER", "resend")
	t.Setenv("RESEND_API_KEY", "")
	t.Setenv("EMAIL_FROM", "from@example.com")
	// clear other selectors
	_ = os.Unsetenv("SMTP_HOST")
	svc := NewEmailService()
	if svc.Provider() != "log" {
		t.Fatalf("expected log fallback, got %s", svc.Provider())
	}
}

// SOCAIAGENT-603: 予定の通知のメール。見出しはエスケープし、宛先が空なら送らない。
func TestEmailService_SendScheduleReminderEmail(t *testing.T) {
	rec := &recordingMailTransport{}
	svc := &EmailService{provider: "recording", from: "noreply@example.com", transport: rec}
	if err := svc.SendScheduleReminderEmail("student@example.com", "今日の予定: <b>A社</b> 面接", "2026年12月10日 15:30", "https://app.example.com/schedule"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rec.messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(rec.messages))
	}
	msg := rec.messages[0]
	if msg.Subject != "【AI就活エージェント】今日の予定: <b>A社</b> 面接" || len(msg.To) != 1 || msg.To[0] != "student@example.com" {
		t.Errorf("subject/to = %q %#v", msg.Subject, msg.To)
	}
	for _, want := range []string{"今日の予定: &lt;b&gt;A社&lt;/b&gt; 面接", "2026年12月10日 15:30", `href="https://app.example.com/schedule"`} {
		if !strings.Contains(msg.HTML, want) {
			t.Errorf("html に %q が無い: %s", want, msg.HTML)
		}
	}
	if strings.Contains(msg.HTML, "<b>A社</b>") {
		t.Errorf("見出しをエスケープしていない: %s", msg.HTML)
	}

	if err := svc.SendScheduleReminderEmail("  ", "x", "y", "z"); err != nil || len(rec.messages) != 1 {
		t.Fatalf("宛先が空でも送った: err=%v count=%d", err, len(rec.messages))
	}
}

// 期限が過ぎた ctx では送らずに戻る（通知の 1 通ごとの上限で、送信そのものを止めるため）。
func TestEmailService_SendScheduleReminderEmailContext_期限切れなら送らない(t *testing.T) {
	rec := &recordingMailTransport{}
	svc := &EmailService{provider: "recording", from: "noreply@example.com", transport: rec}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := svc.SendScheduleReminderEmailContext(ctx, "student@example.com", "今日の予定", "2026年12月10日 15:30", "https://app.example.com/schedule")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if len(rec.messages) != 0 {
		t.Errorf("期限切れなのに送った: %d 通", len(rec.messages))
	}
}

// log は送ったふりをするだけなので、送れる手段とは数えない（お問い合わせが 503 にする根拠。SOCAIAGENT-895）。
func TestCanDeliver(t *testing.T) {
	t.Setenv("EMAIL_PROVIDER", "")
	t.Setenv("RESEND_API_KEY", "")
	t.Setenv("SMTP_HOST", "")
	if NewEmailService().CanDeliver() {
		t.Error("log なのに CanDeliver = true")
	}
	t.Setenv("SMTP_HOST", "smtp.example.com")
	if !NewEmailService().CanDeliver() {
		t.Error("smtp なのに CanDeliver = false")
	}
	var nilSvc *EmailService
	if nilSvc.CanDeliver() {
		t.Error("nil なのに CanDeliver = true")
	}
}

// 件名には学生が入力した予定のタイトルが入る。改行でヘッダーが崩れないよう、空白にしてから使う（#3064 のレビュー）。
func TestEmailService_SendScheduleReminderEmail_件名の改行を空白にする(t *testing.T) {
	rec := &recordingMailTransport{}
	svc := &EmailService{provider: "recording", from: "noreply@example.com", transport: rec}
	if err := svc.SendScheduleReminderEmail("student@example.com", "今日の予定: A社\r\nBcc: x@example.com\n面接\r", "2026年12月10日 15:30", "https://app.example.com/schedule"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	subject := rec.messages[0].Subject
	if strings.ContainsAny(subject, "\r\n") {
		t.Fatalf("件名に改行が残っている: %q", subject)
	}
	if subject != "【AI就活エージェント】今日の予定: A社 Bcc: x@example.com 面接 " {
		t.Fatalf("subject = %q", subject)
	}
}

// 本番・staging には APP_URL しか無い。FRONTEND_URL を読むとリンクが localhost になっていた（SOCAIAGENT-998）
func TestEmailService_LinksUseAppURL(t *testing.T) {
	t.Setenv("APP_URL", "https://app.example.test")
	t.Setenv("FRONTEND_URL", "")

	tests := []struct {
		name string
		send func(*EmailService) error
		want string
	}{
		{"会員登録の確認", func(s *EmailService) error { return s.SendRegistrationEmail("user@example.com", "tok") }, "https://app.example.test/register/confirm?token=tok"},
		{"企業情報投稿の本登録依頼", func(s *EmailService) error {
			return s.SendCompanyEntryThankYouAndInvite("user@example.com", "合成株式会社", "inv")
		}, "https://app.example.test/register/confirm?token=inv"},
		{"企業ポータルの招待", func(s *EmailService) error {
			return s.SendCompanyUserInvite("user@example.com", "合成株式会社", "inv")
		}, "https://app.example.test/company-portal/setup?token=inv"},
		{"企業ポータルのパスワード再設定", func(s *EmailService) error { return s.SendCompanyUserPasswordReset("user@example.com", "rst") }, "https://app.example.test/company-portal/reset-password?token=rst"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &recordingMailTransport{}
			svc := &EmailService{provider: "recording", from: "noreply@example.com", transport: rec}
			if err := tt.send(svc); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(rec.messages) != 1 {
				t.Fatalf("expected 1 message, got %d", len(rec.messages))
			}
			if msg := rec.messages[0]; !strings.Contains(msg.HTML, tt.want) || strings.Contains(msg.HTML, "localhost") {
				t.Errorf("link not %s: %s", tt.want, msg.HTML)
			}
		})
	}
}

package email

import (
	"Backend/internal/idempotency"
	"Backend/internal/logsafe"
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"net/smtp"
	"strings"

	"github.com/resend/resend-go/v3"
)

// mailMessage は送信バックエンド共通のメッセージ表現（#756）。
type mailMessage struct {
	From    string
	To      []string
	Subject string
	HTML    string
	Text    string
}

// mailTransport はメール送信バックエンド。
type mailTransport interface {
	Name() string
	Send(msg mailMessage) error
}

// contextMailTransport は ctx の期限で Dial / 送信を打ち切れるバックエンド。
type contextMailTransport interface {
	SendCtx(ctx context.Context, msg mailMessage) error
}

// logMailTransport は開発用。実送信せずログのみ。
type logMailTransport struct{}

func (t *logMailTransport) Name() string { return "log" }

func (t *logMailTransport) Send(msg mailMessage) error {
	return t.SendCtx(context.Background(), msg)
}

func (t *logMailTransport) SendCtx(ctx context.Context, msg mailMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	bodyLen := len(msg.HTML)
	if bodyLen == 0 {
		bodyLen = len(msg.Text)
	}
	log.Printf("[EmailService] provider=log simulating send to %v subject=%q body=%d bytes\n", logsafe.MaskEmails(msg.To), msg.Subject, bodyLen)
	return nil
}

// smtpMailTransport は従来の SMTP 送信。
type smtpMailTransport struct {
	host     string
	port     int
	user     string
	password string
}

func (t *smtpMailTransport) Name() string { return "smtp" }

func (t *smtpMailTransport) Send(msg mailMessage) error {
	return t.SendCtx(context.Background(), msg)
}

func (t *smtpMailTransport) SendCtx(ctx context.Context, msg mailMessage) error {
	if t.host == "" || msg.From == "" {
		return (&logMailTransport{}).SendCtx(ctx, msg)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	contentType := "text/html; charset=UTF-8"
	body := msg.HTML
	if body == "" {
		contentType = "text/plain; charset=UTF-8"
		body = msg.Text
	}
	toHeader := strings.Join(msg.To, ", ")
	raw := fmt.Sprintf(
		"From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: %s\r\n\r\n%s",
		msg.From, toHeader, msg.Subject, contentType, body,
	)
	addr := fmt.Sprintf("%s:%d", t.host, t.port)
	d := net.Dialer{}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("smtp dial failed: %w", err)
	}
	// ctx が切れたら書き込み中の接続も止める
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	host, _, _ := net.SplitHostPort(addr)
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp client failed: %w", err)
	}
	defer client.Close()
	// smtp.SendMail と同様: 対応していれば認証前に STARTTLS する
	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(&tls.Config{ServerName: host}); err != nil {
			return fmt.Errorf("smtp starttls failed: %w", err)
		}
	}
	if t.user != "" {
		auth := smtp.PlainAuth("", t.user, t.password, t.host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth failed: %w", err)
		}
	}
	if err := client.Mail(msg.From); err != nil {
		return fmt.Errorf("smtp mail failed: %w", err)
	}
	for _, to := range msg.To {
		if err := client.Rcpt(to); err != nil {
			return fmt.Errorf("smtp rcpt failed: %w", err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp data failed: %w", err)
	}
	if _, err := w.Write([]byte(raw)); err != nil {
		_ = w.Close()
		return fmt.Errorf("smtp write failed: %w", err)
	}
	// Close が成功した＝サーバーが 250 で受理した。その後に ctx が切れても送信済みとして扱う
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp close failed: %w", err)
	}
	log.Printf("[EmailService] provider=smtp sent to %v subject=%q\n", logsafe.MaskEmails(msg.To), msg.Subject)
	return nil
}

// resendMailTransport は Resend API 送信。
type resendMailTransport struct {
	client *resend.Client
}

func (t *resendMailTransport) Name() string { return "resend" }

func (t *resendMailTransport) Send(msg mailMessage) error {
	return t.SendCtx(context.Background(), msg)
}

func (t *resendMailTransport) SendCtx(ctx context.Context, msg mailMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if t.client == nil {
		return fmt.Errorf("resend client is not configured")
	}
	params := &resend.SendEmailRequest{
		From:    msg.From,
		To:      msg.To,
		Subject: msg.Subject,
	}
	if msg.HTML != "" {
		params.Html = msg.HTML
	}
	if msg.Text != "" {
		params.Text = msg.Text
	}
	if params.Html == "" && params.Text == "" {
		params.Text = "(empty)"
	}
	// キューのジョブから送るときは、ジョブ ID 由来の冪等キーを付ける。送れていたのに応答を受け取る前に失敗扱いに
	// なった試行を再試行しても、Resend は同じキーのメールを 24 時間はもう一度送らない（SOCAIAGENT-975）。
	// キーが空なら付けない（ジョブ以外からの送信）。
	sent, err := t.client.Emails.SendWithOptions(ctx, params, &resend.SendEmailOptions{IdempotencyKey: idempotency.Key(ctx)})
	if err != nil {
		return fmt.Errorf("resend send failed: %w", err)
	}
	id := ""
	if sent != nil {
		id = sent.Id
	}
	log.Printf("[EmailService] provider=resend sent to %v subject=%q id=%s\n", logsafe.MaskEmails(msg.To), msg.Subject, id)
	return nil
}

// recordingMailTransport はテスト用。送信内容を記録する。
type recordingMailTransport struct {
	messages []mailMessage
}

func (t *recordingMailTransport) Name() string { return "recording" }

func (t *recordingMailTransport) Send(msg mailMessage) error {
	return t.SendCtx(context.Background(), msg)
}

func (t *recordingMailTransport) SendCtx(ctx context.Context, msg mailMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t.messages = append(t.messages, msg)
	return nil
}

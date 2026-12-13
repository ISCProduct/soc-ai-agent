// Package contact はお問い合わせフォームの受付（SOCAIAGENT-895）。
// プライバシーポリシー第7項が案内する窓口で、一般の問い合わせ・開示請求・削除依頼を受ける。
package contact

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"Backend/internal/models"
	"Backend/internal/safego"
)

// Store は問い合わせの保存先。
type Store interface {
	Create(ctx context.Context, q *models.ContactInquiry) error
}

// Notifier は運営への通知手段。ctx の期限で Dial / 送信を打ち切れること。
type Notifier interface {
	SendSystemAlertEmail(ctx context.Context, recipients []string, subject, body string) error
}

// SystemAlerter は EmailService.SendSystemAlertEmailContext が満たす最小面。
type SystemAlerter interface {
	SendSystemAlertEmailContext(ctx context.Context, recipients []string, subject, body string) error
}

// AlertMailer は SystemAlerter を Notifier に載せる薄いアダプタ（main の配線用）。
type AlertMailer struct {
	Email SystemAlerter
}

func (a AlertMailer) SendSystemAlertEmail(ctx context.Context, recipients []string, subject, body string) error {
	if a.Email == nil {
		return fmt.Errorf("email alerter is nil")
	}
	return a.Email.SendSystemAlertEmailContext(ctx, recipients, subject, body)
}

// UserLookup はログイン中の利用者の登録メールアドレスを引く。UserRepository が満たす。
// 通知の期限で打ち切れるよう ctx を受け取る。
type UserLookup interface {
	GetUserByIDContext(ctx context.Context, id uint) (*models.User, error)
}

// Input は検証済みの入力（検証は信頼境界のハンドラで行う）。
type Input struct {
	Category string
	Name     string
	Email    string
	Body     string
	UserID   *uint // 未ログインなら nil
}

// notifyTimeout は通知 1 件を待つ上限。超えたらログに残して諦める（受付は DB に残っている）。
const notifyTimeout = 30 * time.Second

// identityNote は本人確認が要る種別の通知に必ず入れる固定文。
const identityNote = "本人確認未済。登録アカウントのメールアドレスと照合のうえ対応してください。"

type Service struct {
	store       Store
	notifier    Notifier
	recipients  []string
	users       UserLookup
	allowNotify func() bool

	notifyTimeout time.Duration
	wg            sync.WaitGroup
}

// NewService の recipients は運営の通知先。空なら通知せず保存だけする。
// users は返信先と登録メールアドレスの照合に使う（nil なら照合しない）。
// allowNotify は問い合わせ全体の送信枠。false を返したら通知を止める（nil なら常に通知）。
func NewService(store Store, notifier Notifier, recipients []string, users UserLookup, allowNotify func() bool) *Service {
	return &Service{store: store, notifier: notifier, recipients: recipients, users: users, allowNotify: allowNotify, notifyTimeout: notifyTimeout}
}

// Wait は送信中の通知が終わるまで待つ（テスト・停止処理用）。
func (s *Service) Wait() { s.wg.Wait() }

// Submit は問い合わせを保存し、運営へのメール通知をリクエストから切り離して始める。
// 保存できれば成功とする。通知の失敗・未設定・打ち切りはログに残すだけ（受付そのものは DB に残っている）。
// ログには受付番号と種別だけを出し、名前・メールアドレス・本文は出さない。
func (s *Service) Submit(ctx context.Context, in Input) (*models.ContactInquiry, error) {
	q := &models.ContactInquiry{
		UserID:   in.UserID,
		Category: in.Category,
		Name:     in.Name,
		Email:    in.Email,
		Body:     in.Body,
	}
	if err := s.store.Create(ctx, q); err != nil {
		return nil, fmt.Errorf("save contact inquiry: %w", err)
	}

	if len(s.recipients) == 0 || s.notifier == nil {
		slog.Warn("contact inquiry saved without notification: CONTACT_NOTIFY_EMAILS is not set", "inquiry_id", q.ID, "category", q.Category)
		return q, nil
	}
	s.wg.Add(1)
	safego.Go(func() {
		defer s.wg.Done()
		s.notify(q)
	})
	return q, nil
}

func (s *Service) notify(q *models.ContactInquiry) {
	if s.allowNotify != nil && !s.allowNotify() {
		slog.Warn("contact inquiry notification suppressed: global limit reached", "inquiry_id", q.ID, "category", q.Category)
		return
	}
	label := models.ContactCategoryLabels[q.Category]
	// 件名には利用者の入力を入れない（ヘッダーインジェクションを避ける）
	subject := fmt.Sprintf("【AI就活エージェント】お問い合わせ（%s） #%d", label, q.ID)

	// 期限は本文づくり（登録メールアドレスの DB 照合）から掛ける
	ctx, cancel := context.WithTimeout(context.Background(), s.notifyTimeout)
	defer cancel()
	body := s.notificationBody(ctx, q, label)
	if err := s.notifier.SendSystemAlertEmail(ctx, s.recipients, subject, body); err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			slog.Error("contact inquiry notification timed out", "inquiry_id", q.ID, "category", q.Category)
			return
		}
		// エラー文には宛先などが混ざりうるので、型だけ残す
		slog.Error("contact inquiry notification failed", "inquiry_id", q.ID, "category", q.Category, "error_type", fmt.Sprintf("%T", err))
	}
}

// notificationBody は運営向けの本文。利用者の入力は区切りの内側に置き、運営の文と見分けられるようにする。
func (s *Service) notificationBody(ctx context.Context, q *models.ContactInquiry, label string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "お問い合わせを受け付けました。\n\n受付番号: %d\n種別: %s\n", q.ID, label)
	if q.UserID == nil {
		b.WriteString("利用者: 未ログイン\n")
	} else {
		fmt.Fprintf(&b, "利用者: user_id: %d\n返信先と登録メールアドレス: %s\n", *q.UserID, s.emailMatch(ctx, *q.UserID, q.Email))
	}
	if q.Category == models.ContactCategoryDisclosure || q.Category == models.ContactCategoryDeletion {
		fmt.Fprintf(&b, "【本人確認】%s\n", identityNote)
	}
	fmt.Fprintf(&b, "\n--- 本文（利用者の入力・未検証） ---\nお名前: %s\n返信先: %s\n\n%s\n--- 本文ここまで ---\n", q.Name, q.Email, q.Body)
	return b.String()
}

func (s *Service) emailMatch(ctx context.Context, userID uint, email string) string {
	if s.users == nil {
		return "照合できず"
	}
	u, err := s.users.GetUserByIDContext(ctx, userID)
	if err != nil || u == nil {
		return "照合できず"
	}
	if strings.EqualFold(u.Email, email) {
		return "一致"
	}
	return "不一致"
}

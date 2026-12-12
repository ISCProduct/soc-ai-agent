// Package contact はお問い合わせフォームの受付（SOCAIAGENT-895）。
// プライバシーポリシー第7項が案内する窓口で、一般の問い合わせ・開示請求・削除依頼を受ける。
package contact

import (
	"context"
	"fmt"
	"log/slog"

	"Backend/internal/models"
)

// Store は問い合わせの保存先。
type Store interface {
	Create(ctx context.Context, q *models.ContactInquiry) error
}

// Notifier は運営への通知手段。email.EmailService が満たす。
type Notifier interface {
	SendSystemAlertEmail(recipients []string, subject, body string) error
}

// Input は検証済みの入力（検証は信頼境界のハンドラで行う）。
type Input struct {
	Category string
	Name     string
	Email    string
	Body     string
	UserID   *uint // 未ログインなら nil
}

type Service struct {
	store      Store
	notifier   Notifier
	recipients []string
}

// NewService の recipients は運営の通知先。空なら通知せず保存だけする。
func NewService(store Store, notifier Notifier, recipients []string) *Service {
	return &Service{store: store, notifier: notifier, recipients: recipients}
}

// Submit は問い合わせを保存し、運営へメールで知らせる。
// 保存できれば成功とする。通知の失敗・未設定はログに残すだけ（受付そのものは DB に残っている）。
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
	label := models.ContactCategoryLabels[q.Category]
	// 件名には利用者の入力を入れない（ヘッダーインジェクションを避ける）
	subject := fmt.Sprintf("【AI就活エージェント】お問い合わせ（%s） #%d", label, q.ID)
	user := "未ログイン"
	if q.UserID != nil {
		user = fmt.Sprintf("user_id: %d", *q.UserID)
	}
	body := fmt.Sprintf("お問い合わせを受け付けました。\n\n受付番号: %d\n種別: %s\n利用者: %s\nお名前: %s\n返信先: %s\n\n--- 本文 ---\n%s\n",
		q.ID, label, user, q.Name, q.Email, q.Body)
	if err := s.notifier.SendSystemAlertEmail(s.recipients, subject, body); err != nil {
		slog.Error("contact inquiry notification failed", "inquiry_id", q.ID, "category", q.Category, "error", err)
	}
	return q, nil
}

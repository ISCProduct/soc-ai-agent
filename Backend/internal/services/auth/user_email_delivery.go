package auth

import (
	"context"
	"log"
	"time"

	"Backend/domain/repository"
	"Backend/internal/config"
	"Backend/internal/models"
	"Backend/internal/services/email"
)

// userMailSender は学生向けメールの送信面（*email.EmailService）。テストで差し替える。
type userMailSender interface {
	SendVerificationEmailContext(ctx context.Context, user *models.User, token, appURL string) error
	SendReVerificationEmailContext(ctx context.Context, user *models.User, token, appURL string) error
	SendRegistrationEmailContext(ctx context.Context, email, token string) error
	SendPasswordResetEmailContext(ctx context.Context, email, token, appURL string) error
}

// UserEmailDelivery はキューのワーカーから学生向けメールを送る（SOCAIAGENT-969）。
// ジョブには ID と暗号化したトークンしか載せないので、宛先・氏名は ID（仮登録はトークン）で DB から引き直す。
// トークンが今も有効なときだけ送る（再発行・使用済み・期限切れ・退会で使えなくなったリンクは送らない）。
// リンク先は API と同じく設定（config.AppURL）から読む。
type UserEmailDelivery struct {
	users   repository.UserRepository
	pending repository.PendingRegistrationRepository
	mail    userMailSender
	now     func() time.Time
}

// NewUserEmailDelivery はワーカー用の送信を作る。mail が nil なら送らない（API と同じく未設定ならメールは出ない）。
func NewUserEmailDelivery(users repository.UserRepository, pending repository.PendingRegistrationRepository, mail *email.EmailService) *UserEmailDelivery {
	d := &UserEmailDelivery{users: users, pending: pending, now: time.Now}
	if mail != nil {
		d.mail = mail
	}
	return d
}

// DeliverVerificationEmail はメール認証のメールを送る。
func (d *UserEmailDelivery) DeliverVerificationEmail(ctx context.Context, userID uint, token string) error {
	user, ok, err := d.userWithVerificationToken(userID, token, "verification")
	if err != nil || !ok {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return d.mail.SendVerificationEmailContext(ctx, user, token, config.AppURL())
}

// DeliverReVerificationEmail は長期未ログインの再認証のメールを送る。
func (d *UserEmailDelivery) DeliverReVerificationEmail(ctx context.Context, userID uint, token string) error {
	user, ok, err := d.userWithVerificationToken(userID, token, "re-verification")
	if err != nil || !ok {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return d.mail.SendReVerificationEmailContext(ctx, user, token, config.AppURL())
}

// DeliverPasswordResetEmail はパスワード再設定のメールを送る。DB にはトークンのハッシュだけがあるので、ハッシュで照合する。
func (d *UserEmailDelivery) DeliverPasswordResetEmail(ctx context.Context, userID uint, token string) error {
	if d.mail == nil {
		return nil
	}
	user, err := d.users.GetUserByID(userID)
	if err != nil {
		return err
	}
	return d.deliverPasswordReset(ctx, user, token)
}

// DeliverLegacyPasswordResetEmail は旧形式（SOCAIAGENT-969 より前）のパスワード再設定のジョブを送る。
// 旧形式にはユーザー ID が無いので、ジョブのメールアドレスでユーザーを引き、新形式と同じくトークンを照合してから
// DB の宛先へ送る。ローリングデプロイ中に旧タスクの API が積んだジョブを届けるためのもので、次のリリースで消す。
func (d *UserEmailDelivery) DeliverLegacyPasswordResetEmail(ctx context.Context, email, token string) error {
	if d.mail == nil {
		return nil
	}
	user, err := d.users.GetUserByEmail(email)
	if err != nil {
		return err
	}
	return d.deliverPasswordReset(ctx, user, token)
}

// deliverPasswordReset は、トークンのハッシュが今のものと一致し、期限内で、未退会のときだけ再設定のメールを送る。
func (d *UserEmailDelivery) deliverPasswordReset(ctx context.Context, user *models.User, token string) error {
	if user == nil || user.IsWithdrawn() || token == "" || user.PasswordResetTokenHash == nil ||
		*user.PasswordResetTokenHash != hashPasswordResetToken(token) ||
		user.PasswordResetExpiresAt == nil || !d.now().Before(*user.PasswordResetExpiresAt) {
		userID := uint(0)
		if user != nil {
			userID = user.ID
		}
		log.Printf("[UserEmailDelivery] password reset email skipped (no longer valid) user_id=%d", userID)
		return nil
	}
	// メール送信は ctx を受けないので、打ち切られたジョブ（asynq の Timeout・停止）は送る前に止める。
	if err := ctx.Err(); err != nil {
		return err
	}
	return d.mail.SendPasswordResetEmailContext(ctx, user.Email, token, config.AppURL())
}

// DeliverRegistrationEmail は仮登録のメールを送る。宛先は、トークンで引いた期限内の仮登録から読む。
func (d *UserEmailDelivery) DeliverRegistrationEmail(ctx context.Context, token string) error {
	if d.mail == nil {
		return nil
	}
	if token == "" {
		return nil
	}
	pending, err := d.pending.FindByToken(token)
	if err != nil {
		return err
	}
	if pending == nil {
		log.Printf("[UserEmailDelivery] registration email skipped (no longer valid)")
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return d.mail.SendRegistrationEmailContext(ctx, pending.Email, token)
}

// userWithVerificationToken は、確認トークンが今も token のまま・期限内・未退会のユーザーを返す。
// 当てはまらなければ ok=false（送らずに完了する）。
func (d *UserEmailDelivery) userWithVerificationToken(userID uint, token, kind string) (*models.User, bool, error) {
	if d.mail == nil {
		return nil, false, nil
	}
	user, err := d.users.GetUserByID(userID)
	if err != nil {
		return nil, false, err
	}
	if user == nil || user.IsWithdrawn() || token == "" || user.EmailVerificationToken != token ||
		(user.EmailVerificationExpires != nil && !d.now().Before(*user.EmailVerificationExpires)) {
		log.Printf("[UserEmailDelivery] %s email skipped (no longer valid) user_id=%d", kind, userID)
		return nil, false, nil
	}
	return user, true, nil
}

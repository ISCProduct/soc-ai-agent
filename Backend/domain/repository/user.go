// Package repository defines repository interfaces for the domain layer.
// Concrete implementations live in internal/repositories/.
package repository

import (
	"context"
	"time"

	"Backend/internal/models"
)

// UserRepository はユーザー永続化の抽象インターフェース。
type UserRepository interface {
	CreateUser(user *models.User) error
	GetUserByEmail(email string) (*models.User, error)
	GetUserByID(id uint) (*models.User, error)
	// schoolID が非nilの場合は個別校で絞り込む。
	ListUsersPaged(limit, offset int, query string, schoolID *uint) ([]models.User, int64, error)
	// 以下の更新は、用途ごとに決めた列だけを書く（SOCAIAGENT-968）。行を丸ごと保存するメソッドは置かない。
	// (bool, error) を返すものは、条件に合う行が無ければ false（エラーではない）。

	// TouchLastLogin は最終ログイン時刻だけを書く。
	TouchLastLogin(ctx context.Context, userID uint, at time.Time) error
	// UpdatePasswordHash は今のハッシュが oldHash のままの行に限って newHash へ替える（再ハッシュ用）。
	UpdatePasswordHash(ctx context.Context, userID uint, oldHash, newHash string) (bool, error)
	// RequireEmailReVerification は認証済みの印を外し、確認トークンと期限を書く（未退会の行に限る）。
	RequireEmailReVerification(ctx context.Context, userID uint, token string, expires time.Time) (bool, error)
	// MarkEmailVerified は確認トークンが token のままの行に限って認証済みにし、トークンを消す。
	MarkEmailVerified(ctx context.Context, userID uint, token string, at time.Time) (bool, error)
	// SetPasswordResetToken は再設定トークンのハッシュと期限だけを書く（未退会の行に限る）。
	SetPasswordResetToken(ctx context.Context, userID uint, tokenHash string, expires time.Time) (bool, error)
	// CompletePasswordReset はトークンのハッシュが一致し期限内の行に限って、パスワードを替えトークンを消す。
	CompletePasswordReset(ctx context.Context, userID uint, tokenHash, newPasswordHash string, now time.Time) (bool, error)
	// UpdateProfile は本人が編集するプロフィールの列だけを書く（未退会の行に限る）。
	UpdateProfile(ctx context.Context, user *models.User) (bool, error)
	// AdminUpdateUser は管理画面で変えられる列（is_admin・role・name・target_level・school_name）だけを書く（未退会の行に限る）。
	AdminUpdateUser(ctx context.Context, user *models.User) (bool, error)
	// LinkSAMLIdentity は SAML の本人を結びつける。resetCredentials ならメール未確認の行に限り、認証情報も消す。
	LinkSAMLIdentity(ctx context.Context, user *models.User, resetCredentials bool) (bool, error)
	// PromoteGuestUser はゲスト行を本登録内容で条件付き更新する（SOCAIAGENT-721）。
	// WHERE id=? AND is_guest=1 AND is_admin=0 AND withdrawn_at IS NULL。更新できたら true。
	// 日次掃除の退会と重なってゲストでなくなっていれば false（エラーではない）。
	PromoteGuestUser(ctx context.Context, user *models.User) (bool, error)
	DeleteUser(id uint) error
	GetUserByVerificationToken(token string) (*models.User, error)
	// RenewEmailVerification はメール認証トークンと期限だけを、未認証(email_verified_at が NULL)の行に限って更新する。
	// 更新した場合に true を返す。認証済み・存在しない行では false(エラーではない)。
	RenewEmailVerification(userID uint, token string, expires time.Time) (bool, error)
	// GetUserByPasswordResetTokenHash は再設定トークンの SHA-256 hex でユーザーを引く。見つからなければ nil, nil。
	GetUserByPasswordResetTokenHash(ctx context.Context, hash string) (*models.User, error)
	GetUserByOAuth(provider, oauthID string) (*models.User, error)
}

// PendingRegistrationRepository は仮登録の永続化インターフェース。
type PendingRegistrationRepository interface {
	Create(p *models.PendingRegistration) error
	FindByToken(token string) (*models.PendingRegistration, error)
	DeleteByEmail(email string) error
	// DeleteExpired は期限切れ（expires_at <= now）の仮登録を最大 limit 件だけ消し、消した件数を返す。
	DeleteExpired(now time.Time, limit int) (int64, error)
}

// Package repository defines repository interfaces for the domain layer.
// Concrete implementations live in internal/repositories/.
package repository

import (
	"context"
	"errors"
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
	// ListDashboardUsers は管理ダッシュボードのユーザー一覧を、絞り込み後の全員を対象に sort の順で並べてから
	// ページを切り出す（SOCAIAGENT-955）。絞り込みは ListUsersPaged と同じ。sort が不正なら ErrInvalidDashboardUserSort。
	ListDashboardUsers(ctx context.Context, sort DashboardUserSort, limit, offset int, query string, schoolID *uint) ([]models.User, int64, error)
	UpdateUser(user *models.User) error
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

// DashboardUserSort は管理ダッシュボードのユーザー一覧の並び順（SOCAIAGENT-955）。
// SQL には値をそのまま埋め込まず、実装側で決まった ORDER BY に対応づける。
type DashboardUserSort string

const (
	// DashboardUserSortRegisteredDesc 登録日の新しい順（既定）
	DashboardUserSortRegisteredDesc DashboardUserSort = "registered_desc"
	// DashboardUserSortAvgScoreDesc 平均スコアの高い順（スコアなしは最後）
	DashboardUserSortAvgScoreDesc DashboardUserSort = "avg_score_desc"
	// DashboardUserSortAvgScoreAsc 平均スコアの低い順（スコアなしは最後）
	DashboardUserSortAvgScoreAsc DashboardUserSort = "avg_score_asc"
	// DashboardUserSortSessionCountDesc 終了済みの練習回数の多い順
	DashboardUserSortSessionCountDesc DashboardUserSort = "session_count_desc"
)

// ErrInvalidDashboardUserSort は許可していない並び順を渡したときのエラー。
var ErrInvalidDashboardUserSort = errors.New("invalid dashboard user sort")

// Valid は許可している並び順かどうかを返す。
func (s DashboardUserSort) Valid() bool {
	switch s {
	case DashboardUserSortRegisteredDesc, DashboardUserSortAvgScoreDesc,
		DashboardUserSortAvgScoreAsc, DashboardUserSortSessionCountDesc:
		return true
	}
	return false
}

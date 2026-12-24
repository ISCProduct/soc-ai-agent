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
	// 以下の更新は、用途ごとに決めた列だけを書く（SOCAIAGENT-968）。行を丸ごと保存するメソッドは置かない。
	// (bool, error) を返すものは、条件に合う行が無ければ false（エラーではない）。

	// TouchLastLogin はパスワードでのログインを確定する。パスワードのハッシュが確かめたとき（passwordHash）のまま・
	// 未退会の行に限って最終ログイン時刻だけを書き、書けたら true。false ならトークンを出さない。
	TouchLastLogin(ctx context.Context, userID uint, passwordHash string, at time.Time) (bool, error)
	// UpdatePasswordHash は今のハッシュが oldHash のままの行に限って newHash へ替える（再ハッシュ用）。
	UpdatePasswordHash(ctx context.Context, userID uint, oldHash, newHash string) (bool, error)
	// RequireEmailReVerification は認証済みの印を外し、確認トークンと期限を書く（未退会の行に限る）。
	RequireEmailReVerification(ctx context.Context, userID uint, token string, expires time.Time) (bool, error)
	// MarkEmailVerified は確認トークンが token のまま・期限内（期限が無いか at より後）の行に限って認証済みにし、トークンを消す。
	MarkEmailVerified(ctx context.Context, userID uint, token string, at time.Time) (bool, error)
	// SetPasswordResetToken は再設定トークンのハッシュと期限だけを書く（未退会の行に限る）。
	SetPasswordResetToken(ctx context.Context, userID uint, tokenHash string, expires time.Time) (bool, error)
	// CompletePasswordReset はトークンのハッシュが一致し期限内の行に限って、パスワードを替えトークンを消す。
	CompletePasswordReset(ctx context.Context, userID uint, tokenHash, newPasswordHash string, now time.Time) (bool, error)
	// UpdateProfile は本人のプロフィール編集で、changes に入っている列だけを書く（未退会の行に限る）。
	UpdateProfile(ctx context.Context, userID uint, changes ProfileChanges) (bool, error)
	// AdminUpdateUser は管理画面のユーザー編集で、changes に入っている列だけを書く（未退会の行に限る）。
	// 書く項目が無いときは書かず、未退会の行があるかだけを返す。
	// changes.Scope があれば、所属がそのままの行に限る。未退会なのに所属が変わっていたら ErrUserScopeChanged。
	AdminUpdateUser(ctx context.Context, userID uint, changes AdminUserChanges) (bool, error)
	// ListDashboardUsers は管理ダッシュボードのユーザー一覧を、絞り込み後の全員を対象に sort の順で並べてから
	// ページを切り出す（SOCAIAGENT-955）。絞り込みは ListUsersPaged と同じ。sort が不正なら ErrInvalidDashboardUserSort。
	ListDashboardUsers(ctx context.Context, sort DashboardUserSort, limit, offset int, query string, schoolID *uint) ([]models.User, int64, error)
	// PromoteGuestUser はゲスト行を本登録内容で条件付き更新する（SOCAIAGENT-721）。
	// WHERE id=? AND is_guest=1 AND is_admin=0 AND withdrawn_at IS NULL。更新できたら true。
	// 日次掃除の退会と重なってゲストでなくなっていれば false（エラーではない）。
	PromoteGuestUser(ctx context.Context, user *models.User) (bool, error)
	DeleteUser(id uint) error
	GetUserByVerificationToken(token string) (*models.User, error)
	// RenewEmailVerification はメール認証トークンと期限だけを、未認証(email_verified_at が NULL)の行に限って更新する。
	// 更新した場合に true を返す。認証済み・存在しない行では false(エラーではない)。
	RenewEmailVerification(ctx context.Context, userID uint, token string, expires time.Time) (bool, error)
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

// ErrUserScopeChanged は、管理画面の編集で確かめた所属（学園・学校）が、保存までの間に変わっていたことを表す（SOCAIAGENT-1051）。
var ErrUserScopeChanged = errors.New("user scope changed")

// AdminUserChanges は管理画面のユーザー編集で、リクエストに含まれていた項目（SOCAIAGENT-968）。
// nil の項目は書かない。リクエストに無い列を読んだ時点の値で書き戻すと、その間に別の管理者が
// 変えた値（権限の取り消しなど）を戻してしまうため。
type AdminUserChanges struct {
	IsAdmin     *bool
	Role        *string
	Name        *string
	TargetLevel *string
	SchoolName  *string
	// Scope は保存の条件にする所属。担当校に限られる管理者の編集で、担当校かを確かめたときの所属を入れる。
	// 確かめた後に別の処理が所属を変えていたら保存しない（担当外になった利用者を書き換えない。SOCAIAGENT-1051）。
	// nil なら所属を条件にしない（制限の無い管理者）。
	Scope *AdminUserScope
}

// AdminUserScope は利用者の所属（学園と学校）。学校が無い（nil）ことも所属の値として扱う。
type AdminUserScope struct {
	OrganizationID uint
	SchoolID       *uint
}

// ApplyTo は changes の項目を u（応答に使うメモリ上の行）に反映する。DB に書く内容と応答を、同じ changes から作る。
func (c AdminUserChanges) ApplyTo(u *models.User) {
	if c.IsAdmin != nil {
		u.IsAdmin = *c.IsAdmin
	}
	applyString(&u.Role, c.Role)
	applyString(&u.Name, c.Name)
	applyString(&u.TargetLevel, c.TargetLevel)
	applyString(&u.SchoolName, c.SchoolName)
}

// AuditFields は監査ログに残す項目のうち、このリクエストで変えたものだけを返す。
// 変えていない項目を読んだ時点の値で記録すると、その間に別の管理者が変えた値と食い違うため。
func (c AdminUserChanges) AuditFields() map[string]any {
	fields := map[string]any{}
	if c.IsAdmin != nil {
		fields["is_admin"] = *c.IsAdmin
	}
	if c.Role != nil {
		fields["role"] = *c.Role
	}
	if c.TargetLevel != nil {
		fields["target_level"] = *c.TargetLevel
	}
	if c.SchoolName != nil {
		fields["school_name"] = *c.SchoolName
	}
	return fields
}

func applyString(dst *string, v *string) {
	if v != nil {
		*dst = *v
	}
}

// ProfileChanges は本人のプロフィール編集で書く項目（SOCAIAGENT-968）。nil の項目は書かない。
type ProfileChanges struct {
	Name                     *string
	TargetLevel              *string
	SchoolName               *string
	CertificationsAcquired   *string
	CertificationsInProgress *string
	// SetSchoolID が true のときだけ school_id を書く（SchoolID が nil なら NULL にする）。
	// 学校名から school_id を解決できなかったとき（DB の一時的な失敗など）は書かない。
	SetSchoolID bool
	SchoolID    *uint
}

// ApplyTo は changes の項目を u（応答に使うメモリ上の行）に反映する。DB に書く内容と応答を、同じ changes から作る。
func (c ProfileChanges) ApplyTo(u *models.User) {
	applyString(&u.Name, c.Name)
	applyString(&u.TargetLevel, c.TargetLevel)
	applyString(&u.SchoolName, c.SchoolName)
	applyString(&u.CertificationsAcquired, c.CertificationsAcquired)
	applyString(&u.CertificationsInProgress, c.CertificationsInProgress)
	if c.SetSchoolID {
		u.SchoolID = c.SchoolID
	}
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

package auth

import (
	"Backend/domain/repository"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"context"
	"os"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type userRepoAuthStub struct {
	user *models.User
}

func (r *userRepoAuthStub) CreateUser(user *models.User) error {
	r.user = user
	return nil
}
func (r *userRepoAuthStub) GetUserByEmail(email string) (*models.User, error) {
	if r.user != nil && r.user.Email == email {
		// DB から読むのと同じくコピーを返す。同じポインタだと、サービスがメモリ上で書き換えた値が
		// 「DB の今の値」になり、用途ごとの更新の条件（今のハッシュが読んだときのままか等）を確かめられない。
		u := *r.user
		return &u, nil
	}
	return nil, nil
}
func (r *userRepoAuthStub) GetUserByID(id uint) (*models.User, error) {
	if r.user != nil && r.user.ID == id {
		// DB から読むのと同じくコピーを返す。同じポインタだと昇格前に IsGuest を書き換え、
		// PromoteGuestUser の条件判定が常に失敗する。
		u := *r.user
		return &u, nil
	}
	return nil, nil
}
func (r *userRepoAuthStub) ListUsersPaged(limit, offset int, query string, schoolID *uint) ([]models.User, int64, error) {
	return nil, 0, nil
}
func (r *userRepoAuthStub) ListDashboardUsers(context.Context, repository.DashboardUserSort, int, int, string, *uint) ([]models.User, int64, error) {
	return nil, 0, nil
}

// 以下の用途ごとの更新は、実装と同じく決まった列だけを、条件に合うときだけ書く（SOCAIAGENT-968）。
// GetUserByID はコピーを返すので、元ポインタ（r.user）の列を書き換える。
func (r *userRepoAuthStub) live(id uint) *models.User {
	if r.user != nil && r.user.ID == id && r.user.WithdrawnAt == nil {
		return r.user
	}
	return nil
}
func (r *userRepoAuthStub) TouchLastLogin(_ context.Context, userID uint, passwordHash string, at time.Time) (bool, error) {
	u := r.live(userID)
	if u == nil || passwordHash == "" || u.Password != passwordHash {
		return false, nil
	}
	u.LastLoginAt = &at
	return true, nil
}
func (r *userRepoAuthStub) UpdatePasswordHash(_ context.Context, userID uint, oldHash, newHash string) (bool, error) {
	u := r.live(userID)
	if u == nil || u.Password != oldHash {
		return false, nil
	}
	u.Password = newHash
	return true, nil
}
func (r *userRepoAuthStub) RequireEmailReVerification(_ context.Context, userID uint, token string, expires time.Time) (bool, error) {
	u := r.live(userID)
	if u == nil {
		return false, nil
	}
	u.EmailVerifiedAt, u.EmailVerificationToken, u.EmailVerificationExpires = nil, token, &expires
	return true, nil
}
func (r *userRepoAuthStub) MarkEmailVerified(_ context.Context, userID uint, token string, at time.Time) (bool, error) {
	u := r.live(userID)
	if u == nil || token == "" || u.EmailVerificationToken != token {
		return false, nil
	}
	u.EmailVerifiedAt, u.EmailVerificationToken, u.EmailVerificationExpires = &at, "", nil
	return true, nil
}
func (r *userRepoAuthStub) SetPasswordResetToken(_ context.Context, userID uint, tokenHash string, expires time.Time) (bool, error) {
	u := r.live(userID)
	if u == nil {
		return false, nil
	}
	u.PasswordResetTokenHash, u.PasswordResetExpiresAt = &tokenHash, &expires
	return true, nil
}
func (r *userRepoAuthStub) CompletePasswordReset(_ context.Context, userID uint, tokenHash, newPasswordHash string, now time.Time) (bool, error) {
	u := r.live(userID)
	if u == nil || u.PasswordResetTokenHash == nil || *u.PasswordResetTokenHash != tokenHash ||
		u.PasswordResetExpiresAt == nil || !u.PasswordResetExpiresAt.After(now) {
		return false, nil
	}
	u.Password, u.PasswordResetTokenHash, u.PasswordResetExpiresAt = newPasswordHash, nil, nil
	u.AdminTokenNotBefore, u.UserTokenNotBefore = &now, &now
	return true, nil
}
func (r *userRepoAuthStub) UpdateProfile(_ context.Context, userID uint, ch repository.ProfileChanges) (bool, error) {
	u := r.live(userID)
	if u == nil {
		return false, nil
	}
	setIf(&u.Name, ch.Name)
	setIf(&u.TargetLevel, ch.TargetLevel)
	setIf(&u.SchoolName, ch.SchoolName)
	setIf(&u.CertificationsAcquired, ch.CertificationsAcquired)
	setIf(&u.CertificationsInProgress, ch.CertificationsInProgress)
	if ch.SetSchoolID {
		u.SchoolID = ch.SchoolID
	}
	return true, nil
}
func (r *userRepoAuthStub) AdminUpdateUser(_ context.Context, userID uint, ch repository.AdminUserChanges) (bool, error) {
	u := r.live(userID)
	if u == nil {
		return false, nil
	}
	if ch.IsAdmin != nil {
		u.IsAdmin = *ch.IsAdmin
	}
	setIf(&u.Role, ch.Role)
	setIf(&u.Name, ch.Name)
	setIf(&u.TargetLevel, ch.TargetLevel)
	setIf(&u.SchoolName, ch.SchoolName)
	return true, nil
}
func setIf(dst *string, v *string) {
	if v != nil {
		*dst = *v
	}
}
func (r *userRepoAuthStub) PromoteGuestUser(_ context.Context, user *models.User) (bool, error) {
	// 呼び出し時点の DB 相当（昇格前の行）がまだゲスト・非管理者・未退会か見る。
	if r.user == nil || r.user.ID != user.ID || !r.user.IsGuest || r.user.IsAdmin || r.user.WithdrawnAt != nil {
		return false, nil
	}
	// 元のポインタを保ったまま中身を更新する（テストが guest 変数を見ている）。
	*r.user = *user
	return true, nil
}
func (r *userRepoAuthStub) DeleteUser(id uint) error { return nil }
func (r *userRepoAuthStub) RenewEmailVerification(_ context.Context, userID uint, token string, expires time.Time) (bool, error) {
	if r.user == nil || r.user.ID != userID || r.user.EmailVerifiedAt != nil {
		return false, nil
	}
	r.user.EmailVerificationToken = token
	r.user.EmailVerificationExpires = &expires
	return true, nil
}
func (r *userRepoAuthStub) GetUserByVerificationToken(token string) (*models.User, error) {
	return nil, nil
}
func (r *userRepoAuthStub) GetUserByPasswordResetTokenHash(_ context.Context, hash string) (*models.User, error) {
	return nil, nil
}
func (r *userRepoAuthStub) GetUserByOAuth(provider, oauthID string) (*models.User, error) {
	return nil, nil
}

type pendingRepoAuthStub struct{}

func (r *pendingRepoAuthStub) Create(p *models.PendingRegistration) error { return nil }
func (r *pendingRepoAuthStub) FindByToken(token string) (*models.PendingRegistration, error) {
	return nil, nil
}
func (r *pendingRepoAuthStub) DeleteByEmail(email string) error { return nil }
func (r *pendingRepoAuthStub) DeleteExpired(now time.Time, limit int) (int64, error) {
	return 0, nil
}

func TestAuthServiceLoginUsesUserSecretForUserToken(t *testing.T) {
	t.Setenv("ADMIN_SECRET", "admin-secret")
	t.Setenv("USER_SECRET", "user-secret")

	passwordHash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcryptCost)
	if err != nil {
		t.Fatalf("password hash failed: %v", err)
	}
	now := time.Now()
	user := &models.User{
		ID:              1,
		Email:           "user@example.com",
		Password:        string(passwordHash),
		Name:            "User",
		TargetLevel:     "新卒",
		EmailVerifiedAt: &now,
	}
	service := NewAuthService(&userRepoAuthStub{user: user}, &pendingRepoAuthStub{}, nil)

	resp, err := service.Login(LoginRequest{Email: user.Email, Password: "password123"}, 0)
	if err != nil {
		t.Fatalf("login failed: %v", err)
	}

	if resp.UserToken == "" {
		t.Fatal("user token should be issued")
	}
	if !middleware.VerifyUserToken(resp.UserToken, user.ID, user.Email, os.Getenv("USER_SECRET")) {
		t.Fatal("user token should verify with USER_SECRET")
	}
	if middleware.VerifyUserToken(resp.UserToken, user.ID, user.Email, os.Getenv("ADMIN_SECRET")) {
		t.Fatal("user token must not verify with ADMIN_SECRET")
	}
}

func TestAuthServiceGetUserIssuesAdminToken(t *testing.T) {
	t.Setenv("ADMIN_SECRET", "admin-secret")
	t.Setenv("USER_SECRET", "user-secret")

	user := &models.User{
		ID:      7,
		Email:   "admin@example.com",
		Name:    "Admin",
		IsAdmin: true,
	}
	repo := &userRepoAuthStub{}
	repo.user = user
	service := NewAuthService(repo, &pendingRepoAuthStub{}, nil)

	resp, err := service.GetUser(user.ID)
	if err != nil {
		t.Fatalf("GetUser failed: %v", err)
	}
	if resp.Token == "" {
		t.Fatal("admin token should be issued on GetUser")
	}
	if _, err := middleware.ParseAdminToken(resp.Token, user.ID, user.Email, os.Getenv("ADMIN_SECRET")); err != nil {
		t.Fatal("admin token should verify")
	}
}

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
		return r.user, nil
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
func (r *userRepoAuthStub) UpdateUser(user *models.User) error {
	// GetUserByID はコピーを返すので、呼び出し側が持つ元ポインタへ中身を書き戻す。
	if r.user != nil && r.user.ID == user.ID {
		*r.user = *user
		return nil
	}
	r.user = user
	return nil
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
func (r *userRepoAuthStub) RenewEmailVerification(userID uint, token string, expires time.Time) (bool, error) {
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

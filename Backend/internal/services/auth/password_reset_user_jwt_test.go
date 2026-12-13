package auth

import (
	"testing"
	"time"

	"Backend/domain/repository"
	"Backend/internal/models"
)

func TestResetPassword_SetsUserTokenNotBefore(t *testing.T) {
	hash := sha256Hex("tok")
	expires := time.Now().Add(time.Hour)
	repo := &resetRepoStub{userRepoAuthStub: userRepoAuthStub{user: &models.User{
		ID: 3, Email: "student@example.com", PasswordResetTokenHash: &hash, PasswordResetExpiresAt: &expires,
	}}}
	svc := NewAuthService(repo, &pendingRepoAuthStub{}, nil)

	if err := svc.ResetPassword("tok", "newpassword1"); err != nil {
		t.Fatalf("ResetPassword: %v", err)
	}
	if repo.user.UserTokenNotBefore == nil {
		t.Fatal("UserTokenNotBefore が設定されていない")
	}
	if repo.user.AdminTokenNotBefore == nil {
		t.Fatal("AdminTokenNotBefore も設定される")
	}
}

func TestUserDeletionService_EnsureUserJWTNotRevoked(t *testing.T) {
	revoked := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	repo := &withdrawalStateRepo{user: &models.User{ID: 4, UserTokenNotBefore: &revoked}}
	svc := NewUserDeletionService(repo, nil, nil)

	if err := svc.EnsureUserJWTNotRevoked(4, revoked.Add(-time.Minute)); err != ErrUserJWTRevoked {
		t.Fatalf("old jwt err = %v", err)
	}
	if err := svc.EnsureUserJWTNotRevoked(4, revoked); err != nil {
		t.Fatalf("new jwt err = %v", err)
	}
}

type withdrawalStateRepo struct {
	repository.UserWithdrawalRepository
	user *models.User
}

func (r *withdrawalStateRepo) FindWithdrawalState(uint) (*models.User, bool, error) {
	return r.user, true, nil
}

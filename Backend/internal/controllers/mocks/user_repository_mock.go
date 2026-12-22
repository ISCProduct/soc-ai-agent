package mocks

import (
	"Backend/domain/repository"
	"Backend/internal/models"
	"context"
	"time"

	"github.com/stretchr/testify/mock"
)

// UserRepositoryMock UserRepositoryのモック実装
type UserRepositoryMock struct {
	mock.Mock
}

func (m *UserRepositoryMock) CreateUser(user *models.User) error {
	args := m.Called(user)
	return args.Error(0)
}

func (m *UserRepositoryMock) GetUserByEmail(email string) (*models.User, error) {
	args := m.Called(email)
	if v := args.Get(0); v != nil {
		return v.(*models.User), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *UserRepositoryMock) GetUserByID(id uint) (*models.User, error) {
	args := m.Called(id)
	if v := args.Get(0); v != nil {
		return v.(*models.User), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *UserRepositoryMock) ListUsersPaged(limit, offset int, query string, schoolID *uint) ([]models.User, int64, error) {
	args := m.Called(limit, offset, query, schoolID)
	if v := args.Get(0); v != nil {
		return v.([]models.User), args.Get(1).(int64), args.Error(2)
	}
	return nil, 0, args.Error(2)
}

func (m *UserRepositoryMock) ListDashboardUsers(ctx context.Context, sort repository.DashboardUserSort, limit, offset int, query string, schoolID *uint) ([]models.User, int64, error) {
	args := m.Called(sort, limit, offset, query, schoolID)
	if v := args.Get(0); v != nil {
		return v.([]models.User), args.Get(1).(int64), args.Error(2)
	}
	return nil, 0, args.Error(2)
}

func (m *UserRepositoryMock) TouchLastLogin(ctx context.Context, userID uint, passwordHash string, at time.Time) (bool, error) {
	args := m.Called(ctx, userID, passwordHash, at)
	return args.Bool(0), args.Error(1)
}

func (m *UserRepositoryMock) UpdatePasswordHash(ctx context.Context, userID uint, oldHash, newHash string) (bool, error) {
	args := m.Called(ctx, userID, oldHash, newHash)
	return args.Bool(0), args.Error(1)
}

func (m *UserRepositoryMock) RequireEmailReVerification(ctx context.Context, userID uint, token string, expires time.Time) (bool, error) {
	args := m.Called(ctx, userID, token, expires)
	return args.Bool(0), args.Error(1)
}

func (m *UserRepositoryMock) MarkEmailVerified(ctx context.Context, userID uint, token string, at time.Time) (bool, error) {
	args := m.Called(ctx, userID, token, at)
	return args.Bool(0), args.Error(1)
}

func (m *UserRepositoryMock) SetPasswordResetToken(ctx context.Context, userID uint, tokenHash string, expires time.Time) (bool, error) {
	args := m.Called(ctx, userID, tokenHash, expires)
	return args.Bool(0), args.Error(1)
}

func (m *UserRepositoryMock) CompletePasswordReset(ctx context.Context, userID uint, tokenHash, newPasswordHash string, now time.Time) (bool, error) {
	args := m.Called(ctx, userID, tokenHash, newPasswordHash, now)
	return args.Bool(0), args.Error(1)
}

func (m *UserRepositoryMock) UpdateProfile(ctx context.Context, userID uint, changes repository.ProfileChanges) (bool, error) {
	args := m.Called(ctx, userID, changes)
	return args.Bool(0), args.Error(1)
}

func (m *UserRepositoryMock) AdminUpdateUser(ctx context.Context, userID uint, changes repository.AdminUserChanges) (bool, error) {
	args := m.Called(ctx, userID, changes)
	return args.Bool(0), args.Error(1)
}

func (m *UserRepositoryMock) PromoteGuestUser(ctx context.Context, user *models.User) (bool, error) {
	args := m.Called(ctx, user)
	return args.Bool(0), args.Error(1)
}

func (m *UserRepositoryMock) DeleteUser(id uint) error {
	args := m.Called(id)
	return args.Error(0)
}

func (m *UserRepositoryMock) RenewEmailVerification(ctx context.Context, userID uint, token string, expires time.Time) (bool, error) {
	args := m.Called(ctx, userID, token, expires)
	return args.Bool(0), args.Error(1)
}

func (m *UserRepositoryMock) GetUserByVerificationToken(token string) (*models.User, error) {
	args := m.Called(token)
	if v := args.Get(0); v != nil {
		return v.(*models.User), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *UserRepositoryMock) GetUserByPasswordResetTokenHash(_ context.Context, hash string) (*models.User, error) {
	args := m.Called(hash)
	if v := args.Get(0); v != nil {
		return v.(*models.User), args.Error(1)
	}
	return nil, args.Error(1)
}

func (m *UserRepositoryMock) GetUserByOAuth(provider, oauthID string) (*models.User, error) {
	args := m.Called(provider, oauthID)
	if v := args.Get(0); v != nil {
		return v.(*models.User), args.Error(1)
	}
	return nil, args.Error(1)
}

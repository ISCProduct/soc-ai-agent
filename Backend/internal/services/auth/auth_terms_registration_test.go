package auth

import (
	"Backend/internal/models"
	"Backend/internal/terms"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type termsRegistrationUserRepo struct {
	userRepoAuthStub
	events   *[]string
	writeErr error
	accepted terms.Versions
}

func (r *termsRegistrationUserRepo) CreateUser(user *models.User) error {
	*r.events = append(*r.events, "save")
	r.accepted = user.RegistrationConsent
	if r.writeErr != nil {
		return r.writeErr
	}
	return r.userRepoAuthStub.CreateUser(user)
}

type termsRegistrationPendingRepo struct {
	pendingRepoAuthStub
	events *[]string
}

func (r *termsRegistrationPendingRepo) FindByToken(string) (*models.PendingRegistration, error) {
	return &models.PendingRegistration{Email: "student@example.com"}, nil
}

func (r *termsRegistrationPendingRepo) DeleteByEmail(string) error {
	*r.events = append(*r.events, "delete-token")
	return nil
}

func TestRegister_同意の保存が成功してから登録トークンを消す(t *testing.T) {
	versions := terms.Versions{Terms: "2026-12-21", Privacy: terms.PrivacyVersion}
	for _, writeFails := range []bool{false, true} {
		var events []string
		users := &termsRegistrationUserRepo{events: &events}
		if writeFails {
			users.writeErr = errors.New("consent write failed")
		}
		service := NewAuthService(users, &termsRegistrationPendingRepo{events: &events}, nil)
		_, err := service.Register(RegisterRequest{Email: "student@example.com", Password: "password123", Name: "Student", RegistrationToken: "test-registration-link", Versions: versions}, 0, 0)
		require.Equal(t, versions, users.accepted)
		if writeFails {
			require.ErrorIs(t, err, users.writeErr)
			require.Equal(t, []string{"save"}, events)
		} else {
			require.NoError(t, err)
			require.Equal(t, []string{"save", "delete-token"}, events)
		}
	}
}

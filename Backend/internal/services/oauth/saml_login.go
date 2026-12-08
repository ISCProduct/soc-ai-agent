package oauth

import (
	"errors"
	"fmt"
	"time"

	"Backend/internal/models"
	"Backend/internal/services/auth"
	"Backend/internal/services/samlsso"
)

// SAMLProvider は SAML でログインした人の users.oauth_provider。
const SAMLProvider = "saml"

var (
	// ErrSAMLStaffNotRegistered は教職員がまだ登録されていないとき。先生の権限は IdP の属性だけでは付けず、
	// 学校の管理者が登録・承認した人だけを通す（SOCAIAGENT-858）。
	ErrSAMLStaffNotRegistered = errors.New("saml: staff account is not registered")
	// ErrSAMLAccountMismatch は同じメールアドレスのアカウントが、別の学園・学校・IdP の本人に結びついているとき。
	ErrSAMLAccountMismatch = errors.New("saml: account belongs to another school or identity")
	// ErrSAMLAccountWithdrawn は退会したアカウントのとき。
	ErrSAMLAccountWithdrawn = errors.New("saml: account withdrawn")
)

// LoginWithSAML は検証済みの SAML の本人から、ログインするアカウントを探す・結びつける・作る。
//
//   - IdP の本人（学校＋NameID）で見つかれば、そのアカウント。
//   - 無ければ同じメールアドレスのアカウントに結びつける。メールの確認をしていないアカウントは、
//     他人が先に作った可能性があるので、パスワードを消して確認済みにする（IdP が本人を確かめているため）。
//   - それも無ければ学生として作る。教職員（区分の属性が学生でない人）は作らない。
func (s *OAuthService) LoginWithSAML(id samlsso.Identity, school *models.School) (*auth.AuthResponse, error) {
	user, err := s.userRepo.GetUserByOAuth(SAMLProvider, id.SubjectKey)
	if err != nil {
		return nil, fmt.Errorf("failed to get user by oauth: %w", err)
	}
	if user == nil {
		user, err = s.userRepo.GetUserByEmail(id.Email)
		if err != nil {
			return nil, fmt.Errorf("failed to check existing user: %w", err)
		}
		if user != nil {
			if err := s.linkSAML(user, id, school); err != nil {
				return nil, err
			}
		} else {
			if id.IsStaff {
				return nil, ErrSAMLStaffNotRegistered
			}
			now := time.Now()
			user = &models.User{
				Email:           id.Email,
				Name:            id.Name,
				OAuthProvider:   SAMLProvider,
				OAuthID:         id.SubjectKey,
				Role:            models.UserRoleStudent,
				TargetLevel:     "未設定",
				SchoolName:      school.Name,
				SchoolID:        &school.ID,
				OrganizationID:  school.OrganizationID,
				EmailVerifiedAt: &now,
			}
			if err := s.userRepo.CreateUser(user); err != nil {
				return nil, fmt.Errorf("failed to create user: %w", err)
			}
		}
	} else if err := checkSAMLAccount(user, school); err != nil {
		return nil, err
	}
	return s.loginResponse(user, SAMLProvider), nil
}

// checkSAMLAccount はアカウントがこの学校の人か確かめる。システム管理者は学校をまたいでよい。
func checkSAMLAccount(user *models.User, school *models.School) error {
	if user.IsWithdrawn() {
		return ErrSAMLAccountWithdrawn
	}
	if user.IsAdmin {
		return nil
	}
	if user.OrganizationID != school.OrganizationID || (user.SchoolID != nil && *user.SchoolID != school.ID) {
		return ErrSAMLAccountMismatch
	}
	return nil
}

// linkSAML は同じメールアドレスの既存アカウントに、SAML の本人を結びつける。
func (s *OAuthService) linkSAML(user *models.User, id samlsso.Identity, school *models.School) error {
	if err := checkSAMLAccount(user, school); err != nil {
		return err
	}
	// 別の IdP の本人（別の学校の SAML）に結びついたアカウントを、黙って付け替えない
	if user.OAuthProvider == SAMLProvider && user.OAuthID != id.SubjectKey {
		return ErrSAMLAccountMismatch
	}
	user.OAuthProvider = SAMLProvider
	user.OAuthID = id.SubjectKey
	if user.SchoolID == nil && !user.IsAdmin {
		user.SchoolID = &school.ID
	}
	if user.Name == "" {
		user.Name = id.Name
	}
	if user.EmailVerifiedAt == nil {
		now := time.Now()
		user.EmailVerifiedAt = &now
		user.Password = ""
		user.EmailVerificationToken = ""
		user.EmailVerificationExpires = nil
	}
	if err := s.userRepo.UpdateUser(user); err != nil {
		return fmt.Errorf("failed to update user: %w", err)
	}
	return nil
}

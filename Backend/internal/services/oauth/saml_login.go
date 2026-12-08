package oauth

import (
	"errors"
	"fmt"
	"strings"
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
	// 別の学校の SAML の本人に結びついたアカウントを、黙って付け替えない。
	// 同じ学校なら付け替える（学校が IdP を差し替えると本人の目印が変わるため。メールは IdP が確かめている）
	if user.OAuthProvider == SAMLProvider && !strings.HasPrefix(user.OAuthID, samlsso.SchoolPrefix(school.ID)) {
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
	// メールの確認をしていないアカウントは、他人が先に作った恐れがある。その人が持っているもの
	// （パスワード・再設定のトークン・ログイン中のセッション）をすべて無効にしてから結びつける。
	// 確認済みのアカウントは本人のものなので、今のセッションは残す。
	unverified := user.EmailVerifiedAt == nil
	if unverified {
		now := time.Now()
		user.EmailVerifiedAt = &now
		user.Password = ""
		user.EmailVerificationToken = ""
		user.EmailVerificationExpires = nil
		user.PasswordResetTokenHash = nil
		user.PasswordResetExpiresAt = nil
	}
	// セッションは結びつける前に消す。後にすると、消すのに失敗したあと次のログインで
	// IdP の本人として見つかり、消さないまま通ってしまう
	if unverified && s.refreshTokens != nil {
		if err := s.refreshTokens.RevokeAllForUser(user.ID); err != nil {
			return fmt.Errorf("failed to revoke sessions of unverified account: %w", err)
		}
	}
	if err := s.userRepo.UpdateUser(user); err != nil {
		return fmt.Errorf("failed to update user: %w", err)
	}
	return nil
}

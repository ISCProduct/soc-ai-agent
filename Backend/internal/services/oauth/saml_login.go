package oauth

import (
	"Backend/domain/repository"
	"context"
	"errors"
	"fmt"
	"slices"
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
	} else if err := s.checkSAMLAccount(user, school); err != nil {
		return nil, err
	}
	return s.loginResponse(user, SAMLProvider), nil
}

// AdminSchoolLister は教職員の担当校を返す（repositories.SchoolRepository.ListSchoolsForAdmin。学園が一致する学校だけ）。
type AdminSchoolLister interface {
	ListSchoolsForAdmin(userID uint) ([]models.School, error)
}

// SetAdminSchools は教職員の担当校を引くために注入する。未注入なら教職員は SAML でログインできない（fail-closed）。
func (s *OAuthService) SetAdminSchools(l AdminSchoolLister) {
	s.adminSchools = l
}

// isStaffAccount は教職員のアカウント（管理者・職員）か。学生と違い、学校は users.school_id ではなく担当校で決まる。
func isStaffAccount(user *models.User) bool {
	return user.IsAdmin || user.HasStaffRole()
}

// checkSAMLAccount はアカウントがこの学校の人か確かめる。
//
//   - 学生：同じ学園で、学校が未設定かこの学校。
//   - 教職員：この学校が担当校に入っていること。担当校の無い管理者（システム管理者）は学校の IdP では
//     ログインさせない。学校の IdP は学校の管理者が差し替えられるので、全校を見られるアカウントを
//     学校の IdP の言うままに通すと、学校側から全校の権限が取れてしまう。
func (s *OAuthService) checkSAMLAccount(user *models.User, school *models.School) error {
	if user.IsWithdrawn() {
		return ErrSAMLAccountWithdrawn
	}
	if user.OrganizationID != school.OrganizationID {
		return ErrSAMLAccountMismatch
	}
	if !isStaffAccount(user) {
		if user.SchoolID != nil && *user.SchoolID != school.ID {
			return ErrSAMLAccountMismatch
		}
		return nil
	}
	if s.adminSchools == nil {
		return ErrSAMLAccountMismatch
	}
	schools, err := s.adminSchools.ListSchoolsForAdmin(user.ID)
	if err != nil {
		return fmt.Errorf("failed to list admin schools: %w", err)
	}
	if !slices.ContainsFunc(schools, func(sc models.School) bool { return sc.ID == school.ID }) {
		return ErrSAMLAccountMismatch
	}
	return nil
}

// linkSAML は同じメールアドレスの既存アカウントに、SAML の本人を結びつける。
func (s *OAuthService) linkSAML(user *models.User, id samlsso.Identity, school *models.School) error {
	if err := s.checkSAMLAccount(user, school); err != nil {
		return err
	}
	// 別の学校の SAML の本人に結びついたアカウントを、黙って付け替えない。
	// 同じ学校なら付け替える（学校が IdP を差し替えると本人の目印が変わるため。メールは IdP が確かめている）
	if user.OAuthProvider == SAMLProvider && !strings.HasPrefix(user.OAuthID, samlsso.SchoolPrefix(school.ID)) {
		return ErrSAMLAccountMismatch
	}
	// 書く内容（SOCAIAGENT-968）。メモリ上の user（応答に使う）も同じ内容で書き換える。
	link := repository.SAMLLink{OAuthProvider: SAMLProvider, OAuthID: id.SubjectKey}
	user.OAuthProvider = SAMLProvider
	user.OAuthID = id.SubjectKey
	// 学校・名前は、読んだ時点で空のときだけ埋める。書く時点でも空かを SQL の中で見るので、
	// 読んだ後にプロフィールで入れた値を巻き戻さない。
	if user.SchoolID == nil && !isStaffAccount(user) {
		user.SchoolID = &school.ID
		link.FillSchoolID = &school.ID
	}
	if user.Name == "" {
		user.Name = id.Name
		link.FillName = id.Name
	}
	// メールの確認をしていないアカウントは、他人が先に作った恐れがある。その人が持っているもの
	// （パスワード・再設定のトークン・ログイン中のセッション）をすべて無効にしてから結びつける。
	// 確認済みのアカウントは本人のものなので、今のセッションは残す。
	// 読んだ時点で未確認なら、書く時点で確認済みになっていても認証情報を消す（その間の確認も、先に作った人によるかもしれない）。
	unverified := user.EmailVerifiedAt == nil
	if unverified {
		now := time.Now()
		link.ResetCredentials, link.VerifiedAt = true, now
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
	// 結びつけに要る列だけを書く（SOCAIAGENT-968）。0 件なら読んだ後に退会した
	linked, err := s.userRepo.LinkSAMLIdentity(context.Background(), user.ID, link)
	if err != nil {
		return fmt.Errorf("failed to update user: %w", err)
	}
	if !linked {
		return ErrSAMLAccountWithdrawn
	}
	return nil
}

package oauth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"Backend/internal/config"
	"Backend/internal/models"
	"Backend/internal/services/auth"
	"Backend/internal/services/samlsso"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// MicrosoftProvider は Microsoft（Entra ID）でログインした人の users.oauth_provider（SOCAIAGENT-985）。
// users.oauth_id は "<tid>:<oid>"（どちらも不変の GUID）。
const MicrosoftProvider = "microsoft"

// microsoftIssuerTemplate は organizations のメタデータの issuer。テナントごとの発行者のテンプレートで、
// このままでは ID トークンの iss と一致しない。discovery はこの値で通し、発行者は tid から自前で確かめる。
const microsoftIssuerTemplate = config.MicrosoftAuthority + "/{tenantid}/v2.0"

var (
	// ErrMicrosoftUnavailable は Microsoft の設定が無い、または学園の方式が Microsoft でないとき。
	ErrMicrosoftUnavailable = errors.New("microsoft: login is not available")
	// ErrMicrosoftTenantNotAllowed は ID トークンの tid が学園の許可テナントでない、または学園が無効のとき。
	ErrMicrosoftTenantNotAllowed = errors.New("microsoft: tenant is not allowed")
	// ErrMicrosoftDomainNotAllowed はメールが取れない、またはメールのドメインがどの学園のドメインでもないとき。
	ErrMicrosoftDomainNotAllowed = errors.New("microsoft: email domain is not allowed")
	// ErrMicrosoftTenantMismatch はサブドメインの学園や、既存のアカウントの学園と違うとき。
	ErrMicrosoftTenantMismatch = errors.New("microsoft: account belongs to another organization")
	// ErrMicrosoftAccountWithdrawn は退会したアカウントのとき。
	ErrMicrosoftAccountWithdrawn = errors.New("microsoft: account withdrawn")
	// ErrMicrosoftInvalidIDToken は ID トークンの検証に失敗したとき。
	ErrMicrosoftInvalidIDToken = errors.New("microsoft: invalid id token")
)

// MicrosoftOrganizationFinder はメールのドメインから学園を引く（organization.OrganizationService.FindByEmailDomain）。
type MicrosoftOrganizationFinder interface {
	FindByEmailDomain(ctx context.Context, domain string) (*models.Organization, error)
}

// SetMicrosoftOrganizations は学園を引くために注入する。未注入なら Microsoft でのログインは使えない（fail-closed）。
func (s *OAuthService) SetMicrosoftOrganizations(f MicrosoftOrganizationFinder) {
	s.msOrgs = f
}

// MicrosoftAvailable は Microsoft でのログインを使えるか（設定があり、学園を引ける）。
func (s *OAuthService) MicrosoftAvailable() bool {
	return s.oauthConfig != nil && s.oauthConfig.Microsoft != nil && s.msOrgs != nil
}

// MicrosoftOrganizationForEmail はメールのドメインの学園が、有効で方式が Microsoft ならそれを返す。それ以外は nil。
func (s *OAuthService) MicrosoftOrganizationForEmail(ctx context.Context, email string) (*models.Organization, error) {
	domain := samlsso.EmailDomainOf(email)
	if domain == "" || s.msOrgs == nil {
		return nil, nil
	}
	org, err := s.msOrgs.FindByEmailDomain(ctx, domain)
	if err != nil || org == nil {
		return nil, err
	}
	if org.LoginMethod != models.OrgLoginMicrosoft || org.Status == models.OrgStatusDisabled {
		return nil, nil
	}
	return org, nil
}

// MicrosoftAuthURL は Entra の認可の URL を返す。PKCE（S256）・nonce を付け、サインイン画面に
// 入力されたアドレス（login_hint）と組織（domain_hint）を渡す。Cookie は SameSite=Lax なので response_mode=query。
func (s *OAuthService) MicrosoftAuthURL(state, verifier, nonce, email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	return s.oauthConfig.Microsoft.AuthCodeURL(state,
		oauth2.S256ChallengeOption(verifier),
		oauth2.SetAuthURLParam("nonce", nonce),
		oauth2.SetAuthURLParam("response_mode", "query"),
		oauth2.SetAuthURLParam("login_hint", email),
		oauth2.SetAuthURLParam("domain_hint", samlsso.EmailDomainOf(email)),
	)
}

// HandleMicrosoftCallback はコードをトークンに交換し、ID トークンを検証してログインさせる。
// tenantOrgID はサブドメインの学園（0 ならサブドメインなし）。
func (s *OAuthService) HandleMicrosoftCallback(ctx context.Context, code, verifier, nonce string, tenantOrgID uint) (*auth.AuthResponse, error) {
	if !s.MicrosoftAvailable() {
		return nil, ErrMicrosoftUnavailable
	}
	token, err := s.oauthConfig.Microsoft.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, exchangeError(err)
	}
	raw, _ := token.Extra("id_token").(string)
	if raw == "" {
		return nil, fmt.Errorf("%w: missing id_token", ErrMicrosoftInvalidIDToken)
	}
	claims, err := s.verifyMicrosoftIDToken(ctx, raw, nonce)
	if err != nil {
		return nil, err
	}
	return s.loginWithMicrosoft(ctx, claims, tenantOrgID)
}

// microsoftClaims は ID トークンから使う値。
type microsoftClaims struct {
	TenantID          string `json:"tid"`
	ObjectID          string `json:"oid"`
	Email             string `json:"email"`
	PreferredUsername string `json:"preferred_username"`
	Name              string `json:"name"`
}

// microsoftVerifier は署名・aud・exp を確かめる検証器を返す。初回に discovery で署名鍵の URL を取り、以後は使い回す
// （鍵は go-oidc がキャッシュし、知らない kid のときだけ取り直す）。失敗したら次のログインで取り直す。
func (s *OAuthService) microsoftVerifier(ctx context.Context) (*oidc.IDTokenVerifier, error) {
	s.msMu.Lock()
	defer s.msMu.Unlock()
	if s.msVerifier != nil {
		return s.msVerifier, nil
	}
	client := &http.Client{Timeout: 10 * time.Second}
	dctx, cancel := context.WithTimeout(oidc.ClientContext(context.WithoutCancel(ctx), client), 10*time.Second)
	defer cancel()
	// organizations のメタデータの issuer はテンプレートなので、そのまま一致させて discovery だけを通す。
	// 発行者の検証は SkipIssuerCheck にし、verifyMicrosoftIDToken で tid から必ず確かめる。
	dctx = oidc.InsecureIssuerURLContext(dctx, microsoftIssuerTemplate)
	provider, err := oidc.NewProvider(dctx, s.msAuthority+"/"+s.oauthConfig.MicrosoftTenant+"/v2.0")
	if err != nil {
		return nil, fmt.Errorf("microsoft discovery: %w", err)
	}
	// 署名方式は discovery の値に任せず RS256 に固定する（Entra の ID トークンは RS256。none・HS256 は受け入れない）
	s.msVerifier = provider.Verifier(&oidc.Config{
		ClientID:             s.oauthConfig.Microsoft.ClientID,
		SupportedSigningAlgs: []string{oidc.RS256},
		SkipIssuerCheck:      true,
	})
	return s.msVerifier, nil
}

// verifyMicrosoftIDToken は ID トークンを検証する。署名・aud・exp は go-oidc、nonce と発行者はここで確かめる。
// 発行者は Microsoft の「マルチテナントの発行者の検証」どおり、tid が GUID で
// iss が https://login.microsoftonline.com/{tid}/v2.0 と完全に一致することを求める。
// エラーにはトークンの中身（メール・oid など）を入れない。
func (s *OAuthService) verifyMicrosoftIDToken(ctx context.Context, raw, nonce string) (*microsoftClaims, error) {
	v, err := s.microsoftVerifier(ctx)
	if err != nil {
		return nil, err
	}
	tok, err := v.Verify(ctx, raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrMicrosoftInvalidIDToken, err)
	}
	if nonce == "" || subtle.ConstantTimeCompare([]byte(tok.Nonce), []byte(nonce)) != 1 {
		return nil, fmt.Errorf("%w: nonce mismatch", ErrMicrosoftInvalidIDToken)
	}
	var c microsoftClaims
	if err := tok.Claims(&c); err != nil {
		return nil, fmt.Errorf("%w: claims", ErrMicrosoftInvalidIDToken)
	}
	if !models.IsLowerGUID(c.TenantID) {
		return nil, fmt.Errorf("%w: tid is not a guid", ErrMicrosoftInvalidIDToken)
	}
	if tok.Issuer != config.MicrosoftAuthority+"/"+c.TenantID+"/v2.0" {
		return nil, fmt.Errorf("%w: issuer does not match tid", ErrMicrosoftInvalidIDToken)
	}
	if !models.IsLowerGUID(c.ObjectID) {
		return nil, fmt.Errorf("%w: oid is not a guid", ErrMicrosoftInvalidIDToken)
	}
	return &c, nil
}

// microsoftEmail は email、無ければメールの形の preferred_username を小文字で返す。どちらも無ければ空。
func microsoftEmail(c *microsoftClaims) string {
	for _, v := range []string{c.Email, c.PreferredUsername} {
		v = strings.ToLower(strings.TrimSpace(v))
		if samlsso.EmailDomainOf(v) != "" {
			return v
		}
	}
	return ""
}

// loginWithMicrosoft は検証済みの ID トークンから、ログインするアカウントを決める。
// 受け入れるのは「メールのドメインの学園の方式が Microsoft」かつ「tid がその学園の許可テナント」のときだけ。
// 本人は tid＋oid で識別する（email・preferred_username は利用者が変えられるので識別に使わない）。
// 同じメールの既存アカウントには自動で結び付けない（Google と同じ）。新規は学園の学生として作る（学校は決めない）。
func (s *OAuthService) loginWithMicrosoft(ctx context.Context, c *microsoftClaims, tenantOrgID uint) (*auth.AuthResponse, error) {
	if s.msOrgs == nil {
		return nil, ErrMicrosoftUnavailable
	}
	email := microsoftEmail(c)
	if email == "" {
		return nil, ErrMicrosoftDomainNotAllowed
	}
	org, err := s.msOrgs.FindByEmailDomain(ctx, samlsso.EmailDomainOf(email))
	if err != nil {
		return nil, fmt.Errorf("failed to find organization: %w", err)
	}
	switch {
	case org == nil:
		return nil, ErrMicrosoftDomainNotAllowed
	case org.LoginMethod != models.OrgLoginMicrosoft:
		return nil, ErrMicrosoftUnavailable
	case org.Status == models.OrgStatusDisabled,
		org.EntraTenantID == nil || *org.EntraTenantID != c.TenantID:
		return nil, ErrMicrosoftTenantNotAllowed
	case tenantOrgID != 0 && tenantOrgID != org.ID:
		return nil, ErrMicrosoftTenantMismatch
	}

	oauthID := c.TenantID + ":" + c.ObjectID
	user, err := s.userRepo.GetUserByOAuth(MicrosoftProvider, oauthID)
	if err != nil {
		return nil, fmt.Errorf("failed to get user by oauth: %w", err)
	}
	if user != nil {
		if user.IsWithdrawn() {
			return nil, ErrMicrosoftAccountWithdrawn
		}
		if user.OrganizationID != org.ID {
			return nil, ErrMicrosoftTenantMismatch
		}
		return s.loginResponse(user, MicrosoftProvider), nil
	}
	existing, err := s.userRepo.GetUserByEmail(email)
	if err != nil {
		return nil, fmt.Errorf("failed to check existing user: %w", err)
	}
	if existing != nil {
		return nil, ErrOAuthEmailAccountExists
	}
	// メールの確認は「学園のドメイン × 許可テナント」の一致で代える
	now := time.Now()
	user = &models.User{
		Email:           email,
		Name:            c.Name,
		OAuthProvider:   MicrosoftProvider,
		OAuthID:         oauthID,
		Role:            models.UserRoleStudent,
		TargetLevel:     "未設定",
		SchoolName:      config.SchoolName(),
		OrganizationID:  org.ID,
		EmailVerifiedAt: &now,
	}
	if err := s.userRepo.CreateUser(user); err != nil {
		return nil, fmt.Errorf("failed to create user: %w", err)
	}
	return s.loginResponse(user, MicrosoftProvider), nil
}

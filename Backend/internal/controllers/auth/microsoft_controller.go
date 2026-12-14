package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/models"
	authsvc "Backend/internal/services/auth"
	"Backend/internal/services/oauth"

	"github.com/labstack/echo/v4"
	"golang.org/x/oauth2"
)

// MicrosoftLoginer は Microsoft（Entra ID）でのログイン（SOCAIAGENT-985。oauth.OAuthService）。
type MicrosoftLoginer interface {
	MicrosoftAvailable() bool
	MicrosoftOrganizationForEmail(ctx context.Context, email string) (*models.Organization, error)
	MicrosoftAuthURL(state, verifier, nonce, email string) string
	HandleMicrosoftCallback(ctx context.Context, code, verifier, nonce string, tenantOrgID uint) (*authsvc.AuthResponse, error)
}

// SetMicrosoft は Microsoft でのログインを注入する。未注入なら使えない（microsoft_unavailable）。
func (c *OAuthController) SetMicrosoft(m MicrosoftLoginer) {
	c.microsoft = m
}

// microsoftErrorCode は失敗の理由を、ログイン画面で見せる種類に分ける。細かい理由はログにだけ出す。
func microsoftErrorCode(err error) string {
	switch {
	case errors.Is(err, oauth.ErrMicrosoftUnavailable):
		return "microsoft_unavailable"
	case errors.Is(err, oauth.ErrMicrosoftTenantNotAllowed):
		return "microsoft_tenant_not_allowed"
	case errors.Is(err, oauth.ErrMicrosoftDomainNotAllowed):
		return "microsoft_domain_not_allowed"
	case errors.Is(err, oauth.ErrOAuthEmailAccountExists):
		return "microsoft_account_exists"
	case errors.Is(err, oauth.ErrMicrosoftTenantMismatch):
		return "microsoft_tenant_mismatch"
	}
	return "auth_failed"
}

// MicrosoftLogin は Entra のサインイン画面へ送る。
// GET /api/auth/microsoft?email=&bind=&tenant=
// Microsoft の設定が無い、またはアドレスのドメインが方式 Microsoft の有効な学園でなければ送らない。
func (c *OAuthController) MicrosoftLogin(ctx echo.Context) error {
	tenant := ctx.QueryParam("tenant")
	base := c.tenantRedirectBase(tenant)
	if c.microsoft == nil || !c.microsoft.MicrosoftAvailable() {
		return loginErrorRedirect(ctx, base, "microsoft_unavailable")
	}
	email := ctx.QueryParam("email")
	org, err := c.microsoft.MicrosoftOrganizationForEmail(ctx.Request().Context(), email)
	if err != nil {
		slog.Error("[OAuth] Microsoft login: find organization failed", "error", err)
		return loginErrorRedirect(ctx, base, "auth_failed")
	}
	if org == nil {
		return loginErrorRedirect(ctx, base, "microsoft_unavailable")
	}
	w := ctx.Response().Writer
	state, err := middleware.GenerateOAuthState(w)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "Internal Server Error")
	}
	middleware.SetOAuthTenantSlug(w, tenant)
	middleware.SetOAuthBind(w, ctx.QueryParam("bind"))
	verifier := oauth2.GenerateVerifier()
	nonce := oauth2.GenerateVerifier() // 32バイトの乱数（base64url）。nonce にも同じ作り方を使う
	middleware.SetOAuthPKCEVerifier(w, verifier)
	middleware.SetOAuthNonce(w, nonce)
	return ctx.Redirect(http.StatusTemporaryRedirect, c.microsoft.MicrosoftAuthURL(state, verifier, nonce, email))
}

// MicrosoftCallback は Entra からの戻り（response_mode=query）。コードを交換し、ID トークンを検証してログインさせる。
// GET /api/auth/microsoft/callback?code=&state=
// 学校の管理者の「組織全体の同意」の戻り（admin_consent=True）もここに来る。応答の tenant は認可に使わず、完了を知らせるだけ。
func (c *OAuthController) MicrosoftCallback(ctx echo.Context) error {
	w, r := ctx.Response().Writer, ctx.Request()
	tenantSlug := middleware.ConsumeOAuthTenantSlug(w, r)
	bind := middleware.ConsumeOAuthBind(w, r)
	verifier := middleware.ConsumeOAuthPKCEVerifier(w, r)
	nonce := middleware.ConsumeOAuthNonce(w, r)
	base := c.tenantRedirectBase(tenantSlug)

	if ctx.QueryParam("admin_consent") != "" && ctx.QueryParam("code") == "" {
		if ctx.QueryParam("error") != "" {
			return loginErrorRedirect(ctx, base, "auth_failed")
		}
		return loginErrorRedirect(ctx, base, "microsoft_admin_consent_done")
	}
	if !middleware.VerifyOAuthState(w, r) {
		slog.Warn("[OAuth] Microsoft callback: invalid or missing state")
		return loginErrorRedirect(ctx, base, "auth_failed")
	}
	code := ctx.QueryParam("code")
	if code == "" || verifier == "" || nonce == "" {
		return loginErrorRedirect(ctx, base, "auth_failed")
	}
	if c.microsoft == nil {
		return loginErrorRedirect(ctx, base, "microsoft_unavailable")
	}
	resp, err := c.microsoft.HandleMicrosoftCallback(r.Context(), code, verifier, nonce, c.resolveTenantOrgID(tenantSlug))
	if err != nil {
		// エラーにはトークン・メール・oid を入れていない
		reason := microsoftErrorCode(err)
		slog.Warn("[OAuth] Microsoft callback rejected", "reason", reason, "error", err)
		return loginErrorRedirect(ctx, base, reason)
	}
	slog.Info("[OAuth] Microsoft callback ok", "user_id", resp.UserID)
	return c.completeLogin(ctx, "microsoft", base, bind, resp)
}

// schoolLoginOption は「学校のメールアドレス」欄の振り分け先。
type schoolLoginOption struct {
	Method         string `json:"method"`
	Available      *bool  `json:"available,omitempty"`
	SchoolID       uint   `json:"school_id,omitempty"`
	IdPDisplayName string `json:"idp_display_name,omitempty"`
}

// SchoolLoginLookup はメールアドレスのドメインから、学校のアカウントでのログイン方式を返す（SOCAIAGENT-985）。
// GET /api/auth/school-login/lookup?email=
//   - 方式 Microsoft の有効な学園のドメイン → {"method":"microsoft","available":bool}（available=false は設定の無い環境）
//   - それ以外で学校の SAML の有効な設定のドメイン → {"method":"saml","school_id":N,"idp_display_name":"..."}
//   - どちらでもない → 404
func (c *SAMLController) SchoolLoginLookup(ctx echo.Context) error {
	email := ctx.QueryParam("email")
	if m := c.oauth.microsoft; m != nil {
		org, err := m.MicrosoftOrganizationForEmail(ctx.Request().Context(), email)
		if err != nil {
			return httpapi.InternalError(err)
		}
		if org != nil {
			available := m.MicrosoftAvailable()
			return ctx.JSON(http.StatusOK, schoolLoginOption{Method: models.OrgLoginMicrosoft, Available: &available})
		}
	}
	cfg, err := c.svc.FindByEmail(ctx.Request().Context(), email)
	if err != nil {
		return httpapi.InternalError(err)
	}
	if cfg == nil {
		return ctx.JSON(http.StatusNotFound, map[string]string{"error": "not found"})
	}
	return ctx.JSON(http.StatusOK, schoolLoginOption{Method: models.OrgLoginSAML, SchoolID: cfg.SchoolID, IdPDisplayName: cfg.IdPDisplayName})
}

package auth

import (
	"Backend/internal/config"
	"Backend/internal/middleware"
	authsvc "Backend/internal/services/auth"
	ifaces "Backend/internal/services/interfaces"
	"Backend/internal/services/organization"
	"Backend/internal/services/tenantbinding"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"

	"github.com/labstack/echo/v4"
)

type OAuthController struct {
	oauthService  ifaces.OAuthService
	organizations *organization.OrganizationService
	codes         *authsvc.OAuthCodeStore
}

func NewOAuthController(oauthService ifaces.OAuthService, organizations *organization.OrganizationService, codes *authsvc.OAuthCodeStore) *OAuthController {
	return &OAuthController{oauthService: oauthService, organizations: organizations, codes: codes}
}

// completeLogin は OAuth 完了後に FE の /auth/callback へ戻す。
// トークンは URL に載せず、短命コードだけを渡す (SOCAIAGENT-683 / 707)。
// handoff は学園のサブドメインへの受け渡し（SOCAIAGENT-988）か。FE は印（handoff=1）を見て、親ドメインの照合値だけで交換する。
func (c *OAuthController) completeLogin(ctx echo.Context, provider, redirectBase, bind string, resp *authsvc.AuthResponse, handoff bool) error {
	callback, err := c.issueCallbackURL(ctx, provider, redirectBase, bind, resp, handoff)
	if err != nil {
		return ctx.Redirect(http.StatusTemporaryRedirect, redirectBase+"?error=auth_failed")
	}
	return ctx.Redirect(http.StatusTemporaryRedirect, callback)
}

// issueCallbackURL は短命コードを発行し、FE の /auth/callback の URL を返す。失敗の理由はログにだけ出す。
func (c *OAuthController) issueCallbackURL(ctx echo.Context, provider, redirectBase, bind string, resp *authsvc.AuthResponse, handoff bool) (string, error) {
	userData, _ := json.Marshal(resp)
	// ログインを始めたブラウザの照合値が無いと、交換時に本人のブラウザか確かめられない
	if bind == "" {
		log.Printf("[OAuth] %s callback: missing bind", provider)
		return "", errors.New("missing bind")
	}
	code, err := c.codes.Issue(ctx.Request().Context(), userData, bind)
	if err != nil {
		log.Printf("[OAuth] %s callback: issue code: %v", provider, err)
		return "", err
	}
	callback := redirectBase + "/auth/callback?provider=" + provider + "&code=" + url.QueryEscape(code)
	if handoff {
		callback += "&handoff=1"
	}
	return callback, nil
}

// ExchangeCode は OAuth 完了時の短命コードを認証情報と交換する (SOCAIAGENT-683)。
// POST /api/auth/oauth/exchange。FE の Route Handler がサーバー間で呼び、結果を httpOnly Cookie にする。
// verifier はログインを始めたブラウザだけが持つ値で、コード発行時の照合値と合わなければ拒否する。
func (c *OAuthController) ExchangeCode(ctx echo.Context) error {
	var req struct {
		Code     string `json:"code"`
		Verifier string `json:"verifier"`
		// Verifiers は照合値の候補（このホストの分と受け渡しの写し）。どれか1つが合えば通す（SOCAIAGENT-988）
		Verifiers []string `json:"verifiers"`
	}
	if err := ctx.Bind(&req); err != nil || req.Code == "" || (req.Verifier == "" && len(req.Verifiers) == 0) || len(req.Verifiers) > 2 {
		return ctx.JSON(http.StatusBadRequest, map[string]string{"error": "invalid request"})
	}
	verifiers := append([]string{req.Verifier}, req.Verifiers...)
	payload, err := c.codes.Redeem(ctx.Request().Context(), req.Code, verifiers...)
	if err != nil {
		// コード・verifier の値はログに出さない
		log.Printf("[OAuth] code exchange rejected: %v", err)
		return ctx.JSON(http.StatusBadRequest, map[string]string{"error": "invalid or expired code"})
	}
	return ctx.JSONBlob(http.StatusOK, payload)
}

// oauthFailureURL は OAuth のコールバックの失敗の戻り先（SOCAIAGENT-988）。コードは発行しない。
//   - 学園のサブドメインへ移す: <学園>/login?reason=tenant_redirect（そこで改めてログインしてもらう）
//   - 別の学園のサブドメインで拒否: <利用者の学園>/login?reason=tenant_mismatch（案内先が無ければ今のホスト）
//   - それ以外の理由の拒否: <今のホスト>/login?reason=<email_unverified|outside_domain|not_member>
//   - それ以外: <今のホスト>?error=auth_failed（今まで通り）
//
// URL は DB で確かめた slug からだけ作る。
func oauthFailureURL(redirectBase string, err error) string {
	var redirect *tenantbinding.RedirectError
	if !errors.As(err, &redirect) {
		return redirectBase + "?error=auth_failed"
	}
	if redirect.Mismatch && redirect.Reason != tenantbinding.ReasonOtherSchool && redirect.Reason != "" {
		// 未確認・ドメイン外（J6）・この学園の利用者でない: 今のホストのログイン画面で理由と次にすることを出す。
		// reason は tenantbinding の定数だけ（利用者の入力は入らない）
		return redirectBase + "/login?reason=" + url.QueryEscape(redirect.Reason)
	}
	base := redirectBase
	if redirect.Slug != "" || !redirect.Mismatch {
		base = buildTenantURL(config.AppURL(), redirect.Slug)
	}
	if redirect.Mismatch {
		return base + "/login?reason=tenant_mismatch"
	}
	return base + "/login?reason=tenant_redirect"
}

// handoffBase は、ルートで始めたログインを学園のサブドメインへ受け渡すときの戻り先（学園の URL）を返す（SOCAIAGENT-988）。
// 学園への案内（Mismatch=false）で、認証情報があり、FE が学園でも読める照合値の Cookie を置けた（handoff）ときだけ。
// それ以外は空（従来どおり oauthFailureURL で学園のログイン画面へ送る）。URL は DB で確かめた slug からだけ作る。
func handoffBase(err error, resp *authsvc.AuthResponse, handoff bool, bind string) string {
	var redirect *tenantbinding.RedirectError
	if !handoff || bind == "" || resp == nil || !errors.As(err, &redirect) || redirect.Mismatch || redirect.Slug == "" {
		return ""
	}
	return buildTenantURL(config.AppURL(), redirect.Slug)
}

// resolveTenantOrgID はテナントslugからOrganizationIDを解決する。
// slugが空、または解決に失敗した場合は0（テナント制約なし）を返す。
func (c *OAuthController) resolveTenantOrgID(slug string) uint {
	if slug == "" || c.organizations == nil {
		return 0
	}
	org, err := c.organizations.ResolveBySlug(slug)
	if err != nil {
		return 0
	}
	return org.ID
}

// tenantRedirectBase はOAuthエラー時のリダイレクト先ベースURLを返す。
// slugが実在する学園を指す場合はその学園サブドメイン、それ以外(空/未登録/不正な値)は
// 従来通りルートドメイン(config.AppURL())にフォールバックする。DB検証済みのorg.Slugを
// 使うため、Cookie由来の生の値をそのままURLに埋め込むことはない(オープンリダイレクト対策)。
func (c *OAuthController) tenantRedirectBase(slug string) string {
	appURL := config.AppURL()
	if slug == "" || c.organizations == nil {
		return appURL
	}
	org, err := c.organizations.ResolveBySlug(slug)
	if err != nil {
		return appURL
	}
	return buildTenantURL(appURL, org.Slug)
}

// buildTenantURL は appURL のホストへ slug をサブドメインとして付与する。
// slugが空、またはappURLがホストを持たない(パース失敗・相対URL等)場合はappURLをそのまま返す。
func buildTenantURL(appURL, slug string) string {
	if slug == "" {
		return appURL
	}
	parsed, err := url.Parse(appURL)
	if err != nil || parsed.Host == "" {
		return appURL
	}
	parsed.Host = slug + "." + parsed.Host
	return parsed.String()
}

// GoogleLogin Google OAuth認証開始
// GET /api/auth/google
func (c *OAuthController) GoogleLogin(ctx echo.Context) error {
	// state を生成して HttpOnly Cookie に保存（CSRF 対策 #324）
	state, err := middleware.GenerateOAuthState(ctx.Response().Writer)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "Internal Server Error")
	}
	// 学園サブドメインのテナントslugをCookieに保存し、コールバック時に引き継ぐ
	middleware.SetOAuthTenantSlug(ctx.Response().Writer, ctx.QueryParam("tenant"))
	middleware.SetOAuthBind(ctx.Response().Writer, ctx.QueryParam("bind"))
	middleware.SetOAuthHandoff(ctx.Response().Writer, ctx.QueryParam("handoff") == "1")

	url := c.oauthService.GetGoogleAuthURL(state)

	// ブラウザを直接 Google OAuth へリダイレクト
	// クッキーがバックエンドと同一オリジンで設定されるため state 検証が正常に機能する
	return ctx.Redirect(http.StatusTemporaryRedirect, url)
}

// GoogleCallback Google OAuth認証コールバック
// GET /api/auth/google/callback
func (c *OAuthController) GoogleCallback(ctx echo.Context) error {
	// state Cookieより先にテナントslug Cookieを消費する(state検証に失敗した場合も
	// エラーリダイレクト先として使うため。両者は独立したCookieで管理されている)。
	tenantSlug := middleware.ConsumeOAuthTenantSlug(ctx.Response().Writer, ctx.Request())
	bind := middleware.ConsumeOAuthBind(ctx.Response().Writer, ctx.Request())
	handoff := middleware.ConsumeOAuthHandoff(ctx.Response().Writer, ctx.Request())
	redirectBase := c.tenantRedirectBase(tenantSlug)

	// state 検証（CSRF 対策 #324）
	if !middleware.VerifyOAuthState(ctx.Response().Writer, ctx.Request()) {
		log.Printf("[OAuth] Google callback: invalid or missing state from %s", ctx.Request().RemoteAddr)
		return ctx.Redirect(http.StatusTemporaryRedirect, redirectBase+"?error=auth_failed")
	}

	code := ctx.QueryParam("code")
	if code == "" {
		// ユーザーがOAuth同意画面で拒否した場合等、プロバイダはcodeの代わりに
		// error=access_denied等を返す。他のエラーと同様にテナントへリダイレクトする。
		return ctx.Redirect(http.StatusTemporaryRedirect, redirectBase+"?error=auth_failed")
	}

	resp, err := c.oauthService.HandleGoogleCallback(ctx.Request().Context(), code, c.resolveTenantOrgID(tenantSlug))
	if base := handoffBase(err, resp, handoff, bind); base != "" {
		return c.completeLogin(ctx, "google", base, bind, resp, true)
	}
	if err != nil {
		// エラー詳細はサーバーログにのみ記録し、クライアントには汎用コードを返す（#329）
		log.Printf("[OAuth] Google callback error: %v", err)
		return ctx.Redirect(http.StatusTemporaryRedirect, oauthFailureURL(redirectBase, err))
	}

	return c.completeLogin(ctx, "google", redirectBase, bind, resp, false)
}

// GitHubLogin GitHub OAuth認証開始
// GET /api/auth/github
func (c *OAuthController) GitHubLogin(ctx echo.Context) error {
	// state を生成して HttpOnly Cookie に保存（CSRF 対策 #324）
	state, err := middleware.GenerateOAuthState(ctx.Response().Writer)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "Internal Server Error")
	}
	// 学園サブドメインのテナントslugをCookieに保存し、コールバック時に引き継ぐ
	middleware.SetOAuthTenantSlug(ctx.Response().Writer, ctx.QueryParam("tenant"))
	middleware.SetOAuthBind(ctx.Response().Writer, ctx.QueryParam("bind"))
	middleware.SetOAuthHandoff(ctx.Response().Writer, ctx.QueryParam("handoff") == "1")

	url := c.oauthService.GetGitHubAuthURL(state)

	// Accept ヘッダーで JSON が要求されている場合（後方互換）はJSONを返す
	if ctx.Request().Header.Get("Accept") == "application/json" {
		return ctx.JSON(http.StatusOK, map[string]string{
			"auth_url": url,
			"state":    state,
		})
	}

	// ブラウザ直接アクセスはリダイレクト（クッキーが同一オリジンで正しく設定される）
	return ctx.Redirect(http.StatusTemporaryRedirect, url)
}

// GitHubCallback GitHub OAuth認証コールバック
// GET /api/auth/github/callback
func (c *OAuthController) GitHubCallback(ctx echo.Context) error {
	// state Cookieより先にテナントslug Cookieを消費する(state検証に失敗した場合も
	// エラーリダイレクト先として使うため。両者は独立したCookieで管理されている)。
	tenantSlug := middleware.ConsumeOAuthTenantSlug(ctx.Response().Writer, ctx.Request())
	bind := middleware.ConsumeOAuthBind(ctx.Response().Writer, ctx.Request())
	handoff := middleware.ConsumeOAuthHandoff(ctx.Response().Writer, ctx.Request())
	redirectBase := c.tenantRedirectBase(tenantSlug)

	// state 検証（CSRF 対策 #324）
	if !middleware.VerifyOAuthState(ctx.Response().Writer, ctx.Request()) {
		log.Printf("[OAuth] GitHub callback: invalid or missing state from %s", ctx.Request().RemoteAddr)
		return ctx.Redirect(http.StatusTemporaryRedirect, redirectBase+"?error=auth_failed")
	}

	code := ctx.QueryParam("code")
	if code == "" {
		// ユーザーがOAuth同意画面で拒否した場合等、プロバイダはcodeの代わりに
		// error=access_denied等を返す。他のエラーと同様にテナントへリダイレクトする。
		return ctx.Redirect(http.StatusTemporaryRedirect, redirectBase+"?error=auth_failed")
	}

	resp, err := c.oauthService.HandleGitHubCallback(ctx.Request().Context(), code, c.resolveTenantOrgID(tenantSlug))
	if base := handoffBase(err, resp, handoff, bind); base != "" {
		return c.completeLogin(ctx, "github", base, bind, resp, true)
	}
	if err != nil {
		// エラー詳細はサーバーログにのみ記録し、クライアントには汎用コードを返す（#329）
		log.Printf("[OAuth] GitHub callback error: %v", err)
		return ctx.Redirect(http.StatusTemporaryRedirect, oauthFailureURL(redirectBase, err))
	}

	return c.completeLogin(ctx, "github", redirectBase, bind, resp, false)
}

package auth

import (
	"Backend/internal/config"
	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/services/auth"
	"Backend/internal/services/interfaces"
	"Backend/internal/services/refreshtoken"
	"Backend/internal/services/shared"
	"Backend/internal/services/tenantbinding"
	"Backend/internal/terms"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/labstack/echo/v4"
)

// tenantOrgID はリクエストcontextからテナント解決済み組織ID(0の場合はテナント制約なし)を取り出す。
func tenantOrgID(ctx echo.Context) uint {
	id, _ := middleware.TenantOrganizationIDFromContext(ctx.Request().Context())
	return id
}

// tenantBindingResponse は学園の判別でセッションを出さないときの応答（SOCAIAGENT-988）。
//   - 学園のサブドメインへ移す: 409 {"error":"tenant_redirect","redirect_url":"<学園>/login?reason=tenant_redirect"}
//   - 拒否: 403 {"error":"tenant mismatch","reason":"<理由>","redirect_url":"<利用者の学園>/login"}（案内先が無ければ redirect_url なし。
//     未確認のメールは error が "tenant email not verified"）
//
// URL は DB で確かめた slug から作る（リクエストの値は使わない）。メールアドレスは URL に載せない。
func tenantBindingResponse(ctx echo.Context, e *tenantbinding.RedirectError) error {
	if !e.Mismatch {
		return ctx.JSON(http.StatusConflict, map[string]string{
			"error":        "tenant_redirect",
			"code":         "TENANT_REDIRECT",
			"redirect_url": buildTenantURL(config.AppURL(), e.Slug) + "/login?reason=tenant_redirect",
		})
	}
	// reason で拒否の理由を区別する（other_school / email_unverified / outside_domain / not_member）。画面はこれで文を選ぶ
	body := map[string]string{"error": e.Error(), "code": httpapi.ErrCodeForbidden, "reason": e.Reason}
	if e.Slug != "" {
		body["redirect_url"] = buildTenantURL(config.AppURL(), e.Slug) + "/login"
	}
	return ctx.JSON(http.StatusForbidden, body)
}

// isProduction は APP_ENV=production のときのみ true を返す。
func isProduction() bool { return config.IsProduction() }

type AuthController struct {
	authService interfaces.AuthService
	userSecret  string
	termsPolicy terms.Policy
	// codes はルートでのログインを学園のサブドメインへ受け渡す使い捨てコード（OAuth と同じ保管先。SOCAIAGENT-988）。
	// nil なら受け渡さず、学園のサブドメインで改めてログインしてもらう。
	codes *auth.OAuthCodeStore
}

func NewAuthController(authService interfaces.AuthService, userSecret string, termsPolicy terms.Policy) *AuthController {
	return &AuthController{authService: authService, userSecret: userSecret, termsPolicy: termsPolicy}
}

// SetOAuthCodeStore は受け渡しの使い捨てコードの保管先を設定する。OAuthController と同じものを渡す。
func (c *AuthController) SetOAuthCodeStore(codes *auth.OAuthCodeStore) { c.codes = codes }

// handoffResponse はルートでのパスワードのログインを学園のサブドメインへ受け渡す（SOCAIAGENT-988）。
// 認証情報を照合値に結び付けた使い捨てコードにし、409 tenant_redirect の redirect_url を学園の /auth/callback にする。
// ルートではセッションを出さない。コードを出せなければ従来どおり学園で改めてログインしてもらう。
func (c *AuthController) handoffResponse(ctx echo.Context, e *tenantbinding.RedirectError, bind string, resp *auth.AuthResponse) error {
	// 受け渡せない理由はログで区別する（値は出さない）。応答は従来どおり学園で改めてログインする 409
	if c.codes == nil {
		slog.WarnContext(ctx.Request().Context(), "tenant handoff skipped", "reason", "code_store_not_configured")
		return tenantBindingResponse(ctx, e)
	}
	if !middleware.IsOAuthBind(bind) {
		slog.WarnContext(ctx.Request().Context(), "tenant handoff skipped", "reason", "invalid_bind")
		return tenantBindingResponse(ctx, e)
	}
	userData, err := json.Marshal(resp)
	if err != nil {
		slog.WarnContext(ctx.Request().Context(), "tenant handoff skipped", "reason", "marshal_failed", "err", err)
		return tenantBindingResponse(ctx, e)
	}
	code, err := c.codes.Issue(ctx.Request().Context(), userData, bind)
	if err != nil {
		slog.WarnContext(ctx.Request().Context(), "tenant handoff skipped", "reason", "issue_code_failed", "err", err)
		return tenantBindingResponse(ctx, e)
	}
	return ctx.JSON(http.StatusConflict, map[string]string{
		"error":        "tenant_redirect",
		"code":         "TENANT_REDIRECT",
		"redirect_url": buildTenantURL(config.AppURL(), e.Slug) + "/auth/callback?provider=password&code=" + url.QueryEscape(code) + "&handoff=1",
	})
}

// guestUserIDForPromotion は昇格対象のゲストを X-User-Token から特定する。
//
// 対象をボディで受け取らないのは、他人のゲストアカウントを奪えるようにしないため。
// 引き継ぎを希望しているのにトークンが無効なら 0 ではなくエラーにする。
// ここで黙って新規登録にすると、学生は診断をやり直すことになるのに
// 画面上は成功に見える（#1374）。
func (c *AuthController) guestUserIDForPromotion(ctx echo.Context, req auth.RegisterRequest) (uint, error) {
	if !req.PromoteGuest {
		return 0, nil
	}
	if c.userSecret == "" {
		return 0, httpapi.NewAPIError(http.StatusServiceUnavailable, httpapi.ErrCodeValidationError, "guest promotion is not configured")
	}
	token := ctx.Request().Header.Get("X-User-Token")
	if token == "" {
		return 0, httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeValidationError, "ゲストの情報を引き継ぐにはログイン状態が必要です。ページを再読み込みしてからお試しください。")
	}
	userID, _, err := middleware.ParseJWT(token, c.userSecret)
	if err != nil || userID == 0 {
		return 0, httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeValidationError, "ゲストの有効期限が切れています。ページを再読み込みしてからお試しください。")
	}
	return userID, nil
}

// Register 新規ユーザー登録
func (c *AuthController) Register(ctx echo.Context) error {
	var req auth.RegisterRequest
	if err := ctx.Bind(&req); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}
	if err := ctx.Validate(&req); err != nil {
		return err
	}
	accepted, err := c.termsPolicy.Registration(req.Versions)
	if err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, "TERMS_VERSIONS_REQUIRED", err.Error())
	}
	req.Versions = accepted

	promoteGuestUserID, err := c.guestUserIDForPromotion(ctx, req)
	if err != nil {
		return err
	}

	resp, err := c.authService.Register(req, tenantOrgID(ctx), promoteGuestUserID)
	if err != nil {
		var redirect *tenantbinding.RedirectError
		if errors.As(err, &redirect) {
			return tenantBindingResponse(ctx, redirect)
		}
		if apiErr := passwordValidationError(err); apiErr != nil {
			return apiErr
		}
		if errors.Is(err, auth.ErrGuestNotPromotable) {
			return httpapi.NewAPIError(http.StatusConflict, httpapi.ErrCodeValidationError, "このアカウントはゲストではないため引き継げません。ログインしてご利用ください。")
		}
		if errors.Is(err, auth.ErrEmailAlreadyExists) {
			if isProduction() {
				// 経路の区別だけで足りる。メールアドレスは出さない（#1999）。
				slog.WarnContext(ctx.Request().Context(), "register email already exists")
				return httpapi.NewAPIError(http.StatusConflict, httpapi.ErrCodeDuplicateEmail, "Registration failed")
			}
			return httpapi.NewAPIError(http.StatusConflict, httpapi.ErrCodeDuplicateEmail, err.Error())
		}
		if isProduction() {
			slog.WarnContext(ctx.Request().Context(), "register failed", "err", err)
			return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Registration failed")
		}
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, err.Error())
	}

	return ctx.JSON(http.StatusCreated, resp)
}

// Login ログイン
func (c *AuthController) Login(ctx echo.Context) error {
	var req auth.LoginRequest
	if err := ctx.Bind(&req); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}
	if err := ctx.Validate(&req); err != nil {
		return err
	}

	resp, err := c.authService.Login(req, tenantOrgID(ctx))
	if err != nil {
		var redirect *tenantbinding.RedirectError
		if errors.As(err, &redirect) {
			if !redirect.Mismatch && resp != nil {
				return c.handoffResponse(ctx, redirect, req.HandoffBind, resp)
			}
			return tenantBindingResponse(ctx, redirect)
		}
		msg := err.Error()
		if msg == "invalid email or password" || msg == "guest users cannot login" {
			return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, msg)
		}
		if msg == "email_not_verified" || msg == "re_verification_required" {
			return httpapi.NewAPIError(http.StatusForbidden, httpapi.ErrCodeForbidden, msg)
		}
		if msg == "tenant mismatch" {
			return httpapi.NewAPIError(http.StatusForbidden, httpapi.ErrCodeForbidden, msg)
		}
		return httpapi.InternalError(err)
	}

	return ctx.JSON(http.StatusOK, resp)
}

// CreateGuest ゲストユーザー作成
func (c *AuthController) CreateGuest(ctx echo.Context) error {
	resp, err := c.authService.CreateGuestUser(tenantOrgID(ctx))
	if err != nil {
		return httpapi.InternalError(err)
	}

	return ctx.JSON(http.StatusCreated, resp)
}

// GetUser ユーザー情報取得
func (c *AuthController) GetUser(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}

	resp, err := c.authService.GetUser(userID)
	if err != nil {
		if errors.Is(err, auth.ErrUserNotFound) {
			return httpapi.NewAPIError(http.StatusNotFound, httpapi.ErrCodeNotFound, err.Error())
		}
		return httpapi.InternalError(err)
	}

	return ctx.JSON(http.StatusOK, resp)
}

// RequestRegistration メールアドレスに確認リンクを送信
func (c *AuthController) RequestRegistration(ctx echo.Context) error {
	var body struct {
		Email string `json:"email" validate:"required"`
	}
	if err := ctx.Bind(&body); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}
	if err := ctx.Validate(&body); err != nil {
		return err
	}
	key, ok := auth.NormalizeEmail(body.Email)
	if !ok {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "メールアドレスの形式が正しくありません")
	}
	// 宛先単位の上限。存在の有無に関係なく消費するので、応答からアカウントの有無は分からない。
	if !middleware.RegistrationRequestEmailRateLimiter.Allow(key) {
		return echo.NewHTTPError(http.StatusTooManyRequests, "Too Many Requests: リクエスト上限に達しました。しばらく待ってから再試行してください。")
	}

	if err := c.authService.RequestRegistration(strings.TrimSpace(body.Email)); err != nil {
		if isProduction() {
			slog.WarnContext(ctx.Request().Context(), "request registration failed", "email", auth.MaskEmail(body.Email), "err", err)
			return ctx.JSON(http.StatusOK, map[string]string{"message": "confirmation email sent"})
		}
		if errors.Is(err, auth.ErrEmailAlreadyExists) {
			return httpapi.NewAPIError(http.StatusConflict, httpapi.ErrCodeDuplicateEmail, err.Error())
		}
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, err.Error())
	}

	return ctx.JSON(http.StatusOK, map[string]string{"message": "confirmation email sent"})
}

// VerifyRegistration 仮登録トークンを検証してメールアドレスを返す。
// トークンは query または JSON body `{ "token": "..." }` を受け付ける（#1079）。
func (c *AuthController) VerifyRegistration(ctx echo.Context) error {
	token := registrationTokenFromRequest(ctx)
	if token == "" {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "token is required")
	}

	email, err := c.authService.ValidateRegistrationToken(token)
	if err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, err.Error())
	}

	return ctx.JSON(http.StatusOK, map[string]string{"email": email, "token": token})
}

func registrationTokenFromRequest(ctx echo.Context) string {
	if t := strings.TrimSpace(ctx.QueryParam("token")); t != "" {
		return t
	}
	var body struct {
		Token string `json:"token"`
	}
	_ = ctx.Bind(&body)
	return strings.TrimSpace(body.Token)
}

// UpdateProfile ユーザープロフィール更新
func (c *AuthController) UpdateProfile(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}

	var req auth.UpdateProfileRequest
	if err := ctx.Bind(&req); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}
	req.UserID = userID

	resp, err := c.authService.UpdateProfile(req)
	if err != nil {
		if errors.Is(err, auth.ErrUserNotFound) {
			return httpapi.NewAPIError(http.StatusNotFound, httpapi.ErrCodeNotFound, err.Error())
		}
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, err.Error())
	}

	return ctx.JSON(http.StatusOK, resp)
}

// RequestPasswordReset POST /api/auth/forgot-password
func (c *AuthController) RequestPasswordReset(ctx echo.Context) error {
	var body struct {
		Email string `json:"email"`
	}
	if err := ctx.Bind(&body); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}

	// エラーがあっても常に200を返す（情報漏洩防止）
	if err := c.authService.RequestPasswordReset(body.Email); err != nil {
		slog.WarnContext(ctx.Request().Context(), "request password reset failed", "err", err)
	}

	return ctx.JSON(http.StatusOK, map[string]string{"message": "パスワードリセットメールを送信しました"})
}

// ResendVerification POST /api/auth/resend-verification
// メール認証の期限切れ・未着のとき、未認証のユーザーが認証メールを再送してもらう。
func (c *AuthController) ResendVerification(ctx echo.Context) error {
	var body struct {
		Email string `json:"email"`
	}
	if err := ctx.Bind(&body); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}

	// 結果にかかわらず、常に同じ応答を返す(アカウントの有無・認証済みか否かを漏らさない)。
	// サーバー側の失敗はログに残して握りつぶす。
	if err := c.authService.ResendVerificationEmail(body.Email); err != nil {
		slog.WarnContext(ctx.Request().Context(), "resend verification failed", "err", err)
	}

	return ctx.JSON(http.StatusOK, map[string]string{"message": "該当するアカウントがある場合は、認証メールを送信しました。届かない場合は、迷惑メールフォルダもご確認ください。"})
}

// ResetPassword POST /api/auth/reset-password
func (c *AuthController) ResetPassword(ctx echo.Context) error {
	var body struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := ctx.Bind(&body); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}

	if err := c.authService.ResetPassword(body.Token, body.Password); err != nil {
		if apiErr := passwordValidationError(err); apiErr != nil {
			slog.WarnContext(ctx.Request().Context(), "reset password validation failed") // パスワード・トークンは出さない
			return apiErr
		}
		if errors.Is(err, auth.ErrPasswordResetTokenInvalid) {
			return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "パスワード再設定リンクが無効か、有効期限が切れています。もう一度再設定メールを送ってください")
		}
		// DB・bcrypt などの内部エラー文は利用者に返さない（SOCAIAGENT-693）
		return httpapi.InternalError(err)
	}

	return ctx.JSON(http.StatusOK, map[string]string{"message": "パスワードをリセットしました"})
}

// VerifyEmail メール認証トークンを検証してアカウントを有効化する
func (c *AuthController) VerifyEmail(ctx echo.Context) error {
	token := ctx.QueryParam("token")
	if token == "" {
		var req struct {
			Token string `json:"token"`
		}
		// クエリにトークンが無いときだけボディを読む。
		// その状況で壊れたボディが来たのなら、黙って空トークン扱いにせず不正リクエストとして返す。
		if err := ctx.Bind(&req); err != nil {
			return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
		}
		token = req.Token
	}
	if err := c.authService.VerifyEmail(token); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, err.Error())
	}
	return ctx.JSON(http.StatusOK, map[string]string{"message": "メールアドレスを確認しました。ログインしてください。"})
}

// DeleteAccount アカウントを退会処理する（論理削除。保持期間後に物理削除）
// DELETE /api/auth/account
func (c *AuthController) DeleteAccount(ctx echo.Context) error {
	userID, ok := httpapi.UserID(ctx)
	if !ok {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "Unauthorized")
	}

	if err := c.authService.DeleteAccount(userID); err != nil {
		return httpapi.InternalError(err)
	}

	return ctx.JSON(http.StatusOK, map[string]string{"message": "アカウントを退会処理しました"})
}

// refreshRequest はリフレッシュ/ログアウトのリクエストボディ (#616)
type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// Refresh リフレッシュトークンをローテーションして新しいトークンペアを返す
// POST /api/auth/refresh
func (c *AuthController) Refresh(ctx echo.Context) error {
	var req refreshRequest
	if err := ctx.Bind(&req); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}
	if req.RefreshToken == "" {
		return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "refresh_token is required")
	}

	resp, err := c.authService.RefreshSession(req.RefreshToken)
	if err != nil {
		if errors.Is(err, refreshtoken.ErrInvalidRefreshToken) {
			return httpapi.NewAPIError(http.StatusUnauthorized, httpapi.ErrCodeUnauthorized, "invalid refresh token")
		}
		return httpapi.InternalError(err)
	}

	return ctx.JSON(http.StatusOK, resp)
}

// Logout リフレッシュトークンを失効させる
// POST /api/auth/logout
func (c *AuthController) Logout(ctx echo.Context) error {
	var req refreshRequest
	if err := ctx.Bind(&req); err != nil {
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "Invalid request body")
	}

	if err := c.authService.LogoutSession(req.RefreshToken); err != nil {
		return httpapi.InternalError(err)
	}

	return ctx.JSON(http.StatusOK, map[string]string{"message": "ログアウトしました"})
}

// passwordValidationError はパスワードの長さの検証エラーを、理由が分かる 400 にする。該当しなければ nil (SOCAIAGENT-693)。
func passwordValidationError(err error) error {
	switch {
	case errors.Is(err, shared.ErrPasswordTooShort):
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "パスワードは8文字以上で入力してください")
	case errors.Is(err, shared.ErrPasswordTooLong):
		return httpapi.NewAPIError(http.StatusBadRequest, httpapi.ErrCodeValidationError, "パスワードは72バイト以内（半角72文字、全角はおよそ24文字）で入力してください")
	}
	return nil
}

package routes

import (
	authcontrollers "Backend/internal/controllers/auth"
	"Backend/internal/middleware"
	"Backend/internal/services/auth"
	"log/slog"
	"net/http"

	"github.com/labstack/echo/v4"
	echomw "github.com/labstack/echo/v4/middleware"
)

// SetupAuthRoutes 認証関連のルーティング設定
func SetupAuthRoutes(api *echo.Group, authController *authcontrollers.AuthController, oauthController *authcontrollers.OAuthController, userSecret string, access auth.UserAccessGuard, orgs OrganizationIDResolver) {
	auth := api.Group("/auth")

	// 認証不要エンドポイント
	auth.POST("/request-registration", authController.RequestRegistration, echoRegistrationRequestRateLimit(), echomw.BodyLimit("4K"))
	// トークンを受け取る認証不要の API には、企業ポータル（register・accept-invite・reset-password）と同じ値の
	// IP 単位の制限を掛ける（SOCAIAGENT-991）。ログインとは別に数える（echoAuthTokenRateLimit）。
	auth.POST("/verify-registration", authController.VerifyRegistration, echoAuthTokenRateLimit(), echomw.BodyLimit("4K"))
	auth.POST("/register", authController.Register, echoAuthTokenRateLimit())
	auth.POST("/login", authController.Login, echoLoginRateLimit())
	auth.POST("/guest", authController.CreateGuest, echoGuestCreateRateLimit())
	auth.GET("/verify-email", authController.VerifyEmail, echoAuthTokenRateLimit())
	auth.POST("/forgot-password", authController.RequestPasswordReset, echoPasswordResetRateLimit())
	auth.POST("/resend-verification", authController.ResendVerification, echoResendVerificationRateLimit(), echomw.BodyLimit("4K"))
	auth.POST("/reset-password", authController.ResetPassword, echoAuthTokenRateLimit(), echomw.BodyLimit("4K"))
	// トークンリフレッシュ・ログアウト（リフレッシュトークン自体が認証情報 #616）
	auth.POST("/refresh", authController.Refresh)
	auth.POST("/logout", authController.Logout)
	auth.GET("/google", oauthController.GoogleLogin)
	auth.GET("/google/callback", oauthController.GoogleCallback)
	auth.GET("/github", oauthController.GitHubLogin)
	auth.GET("/github/callback", oauthController.GitHubCallback)
	// OAuth 完了時の短命コードの交換。FE の Route Handler からサーバー間で呼ぶ (SOCAIAGENT-683)
	auth.POST("/oauth/exchange", oauthController.ExchangeCode, echomw.BodyLimit("4K"))

	// 認証必須エンドポイント（X-User-Token JWTヘッダーが必要）
	authProtected := api.Group("/auth", EchoUserAuth(userSecret, access, orgs))
	authProtected.GET("/user", authController.GetUser)
	authProtected.PUT("/profile", authController.UpdateProfile)
	authProtected.POST("/profile", authController.UpdateProfile) // POST互換（旧クライアント対応）
	authProtected.DELETE("/account", authController.DeleteAccount)

	// Issue #613: 明示的な本人退会パス（/api/auth/account と同等）
	users := api.Group("/users", EchoUserAuth(userSecret, access, orgs))
	users.DELETE("/me", authController.DeleteAccount)
}

// echoLoginRateLimit はログインエンドポイント用のEchoネイティブレート制限ミドルウェア
func echoLoginRateLimit() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ip := middleware.GetClientIP(c.Request())
			if !middleware.LoginRateLimiter.Allow(ip) {
				return echo.NewHTTPError(http.StatusTooManyRequests, "Too Many Requests: お試し回数の上限に達しました。しばらく待ってから再試行してください。")
			}
			return next(c)
		}
	}
}

// echoAuthTokenRateLimit は学生側の、トークンを受け取る認証不要の API 用のレート制限ミドルウェア（SOCAIAGENT-991）。
// ログインの制限器（LoginRateLimiter）とは別に数える。
func echoAuthTokenRateLimit() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ip := middleware.GetClientIP(c.Request())
			if !middleware.AuthTokenRateLimiter.Allow(ip) {
				return echo.NewHTTPError(http.StatusTooManyRequests, "Too Many Requests: お試し回数の上限に達しました。しばらく待ってから再試行してください。")
			}
			return next(c)
		}
	}
}

// echoResendVerificationRateLimit は認証メール再送エンドポイント用のレート制限ミドルウェア
func echoResendVerificationRateLimit() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ip := middleware.GetClientIP(c.Request())
			if !middleware.VerificationResendRateLimiter.Allow(ip) {
				return echo.NewHTTPError(http.StatusTooManyRequests, "Too Many Requests: リクエスト上限に達しました。しばらく待ってから再試行してください。")
			}
			return next(c)
		}
	}
}

// echoRegistrationRequestRateLimit は登録申請エンドポイント用のIP単位のレート制限ミドルウェア
func echoRegistrationRequestRateLimit() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ip := middleware.GetClientIP(c.Request())
			if !middleware.RegistrationRequestRateLimiter.Allow(ip) {
				return echo.NewHTTPError(http.StatusTooManyRequests, "Too Many Requests: リクエスト上限に達しました。しばらく待ってから再試行してください。")
			}
			return next(c)
		}
	}
}

// echoPasswordResetRateLimit はパスワードリセットエンドポイント用のEchoネイティブレート制限ミドルウェア
func echoPasswordResetRateLimit() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ip := middleware.GetClientIP(c.Request())
			if !middleware.PasswordResetRateLimiter.Allow(ip) {
				return echo.NewHTTPError(http.StatusTooManyRequests, "Too Many Requests: リクエスト上限に達しました。しばらく待ってから再試行してください。")
			}
			return next(c)
		}
	}
}

// echoGuestCreateRateLimit はゲスト作成エンドポイント用の IP 単位のレート制限ミドルウェア (SOCAIAGENT-689)
func echoGuestCreateRateLimit() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ip := middleware.GetClientIP(c.Request())
			if !middleware.GuestCreateRateLimiter.Allow(ip) {
				slog.Warn("guest create rate limited") // IP の生値は出さない
				return echo.NewHTTPError(http.StatusTooManyRequests, "Too Many Requests: リクエスト上限に達しました。しばらく待ってから再試行してください。")
			}
			return next(c)
		}
	}
}

package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Backend/internal/middleware"

	"github.com/labstack/echo/v4"
)

// トークンを受け取る認証不要の API が、企業ポータルと同じくログインと同じ IP 単位の制限で、
// ハンドラーに届く前に 429 で止まることを確かめる（SOCAIAGENT-991）。
func TestAuthTokenRoutes_AreRateLimitedLikeCompanyPortal(t *testing.T) {
	paths := []string{
		"/api/auth/verify-registration",
		"/api/auth/register",
		"/api/auth/reset-password",
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			orig := middleware.LoginRateLimiter
			limiter := &denyAllLimiter{}
			middleware.LoginRateLimiter = limiter
			t.Cleanup(func() { middleware.LoginRateLimiter = orig })

			e := echo.New()
			// コントローラは nil のまま。ハンドラーまで届けば nil 参照で落ちるので、
			// 429 で止まっていること自体が、制限がハンドラーより先に動いている証拠になる。
			SetupAuthRoutes(e.Group("/api"), nil, nil, "secret", nil, nil)

			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"token":"x","password":"y"}`))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			req.RemoteAddr = "203.0.113.9:4321"
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("status = %d, want 429", rec.Code)
			}
			if len(limiter.keys) != 1 || limiter.keys[0] != "203.0.113.9" {
				t.Fatalf("IP をキーに制限する: %v", limiter.keys)
			}
		})
	}
}

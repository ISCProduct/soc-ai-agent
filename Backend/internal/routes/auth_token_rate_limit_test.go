package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Backend/internal/middleware"

	"github.com/labstack/echo/v4"
)

// 学生側の、トークンを受け取る認証不要の API が、IP 単位の制限でハンドラーに届く前に 429 で止まること、
// その制限がログインとは別に数えられることを確かめる（SOCAIAGENT-991）。

// recordingLimiter は呼ばれたキーを記録し、allow を返す。
type recordingLimiter struct {
	allow bool
	keys  []string
}

func (l *recordingLimiter) Allow(key string) bool { l.keys = append(l.keys, key); return l.allow }

var authTokenRoutes = []struct{ method, path string }{
	{http.MethodPost, "/api/auth/verify-registration"},
	{http.MethodPost, "/api/auth/register"},
	{http.MethodPost, "/api/auth/reset-password"},
	{http.MethodGet, "/api/auth/verify-email?token=x"},
}

func TestAuthTokenRoutes_AreRateLimitedSeparatelyFromLogin(t *testing.T) {
	for _, r := range authTokenRoutes {
		t.Run(r.path, func(t *testing.T) {
			origToken, origLogin := middleware.AuthTokenRateLimiter, middleware.LoginRateLimiter
			token := &recordingLimiter{allow: false}
			login := &recordingLimiter{allow: true}
			middleware.AuthTokenRateLimiter, middleware.LoginRateLimiter = token, login
			t.Cleanup(func() { middleware.AuthTokenRateLimiter, middleware.LoginRateLimiter = origToken, origLogin })

			e := echo.New()
			// コントローラは nil のまま。ハンドラーまで届けば nil 参照で落ちるので、
			// 429 で止まっていること自体が、制限がハンドラーより先に動いている証拠になる。
			SetupAuthRoutes(e.Group("/api"), nil, nil, "secret", nil, nil)

			req := httptest.NewRequest(r.method, r.path, strings.NewReader(`{"token":"x","password":"y"}`))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			req.RemoteAddr = "203.0.113.9:4321"
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("status = %d, want 429", rec.Code)
			}
			if len(token.keys) != 1 || token.keys[0] != "203.0.113.9" {
				t.Fatalf("IP をキーに、トークン系の制限器で制限する: %v", token.keys)
			}
			if len(login.keys) != 0 {
				t.Fatalf("ログインの制限器の回数を使った（トークン系の連打でログインが 429 になる）: %v", login.keys)
			}
		})
	}
}

// ログインはトークン系の制限器を使わない（トークン系が上限でもログインは通る）。
func TestLoginRoute_DoesNotUseAuthTokenLimiter(t *testing.T) {
	origToken, origLogin := middleware.AuthTokenRateLimiter, middleware.LoginRateLimiter
	token := &recordingLimiter{allow: false}
	login := &recordingLimiter{allow: false}
	middleware.AuthTokenRateLimiter, middleware.LoginRateLimiter = token, login
	t.Cleanup(func() { middleware.AuthTokenRateLimiter, middleware.LoginRateLimiter = origToken, origLogin })

	e := echo.New()
	SetupAuthRoutes(e.Group("/api"), nil, nil, "secret", nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	req.RemoteAddr = "203.0.113.9:4321"
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusTooManyRequests || len(login.keys) != 1 {
		t.Fatalf("ログインはログインの制限器で止まる: status=%d login=%v", rec.Code, login.keys)
	}
	if len(token.keys) != 0 {
		t.Fatalf("ログインがトークン系の制限器を使った: %v", token.keys)
	}
}

// 上限に届いていなければ、次の処理（ハンドラー）へ進む。
func TestEchoAuthTokenRateLimit_AllowsUnderLimit(t *testing.T) {
	orig := middleware.AuthTokenRateLimiter
	token := &recordingLimiter{allow: true}
	middleware.AuthTokenRateLimiter = token
	t.Cleanup(func() { middleware.AuthTokenRateLimiter = orig })

	e := echo.New()
	reached := false
	e.POST("/x", func(c echo.Context) error {
		reached = true
		return c.NoContent(http.StatusNoContent)
	}, echoAuthTokenRateLimit())
	req := httptest.NewRequest(http.MethodPost, "/x", nil)
	req.RemoteAddr = "203.0.113.9:4321"
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if !reached || rec.Code != http.StatusNoContent {
		t.Fatalf("上限内なのにハンドラーへ進まない: reached=%v status=%d", reached, rec.Code)
	}
	if len(token.keys) != 1 || token.keys[0] != "203.0.113.9" {
		t.Fatalf("IP をキーに数える: %v", token.keys)
	}
}

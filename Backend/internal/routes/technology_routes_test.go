package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
)

// 技術マスターの検索は、学生トークンがあれば学生の認証、無ければ企業の認証を通す（SOCAIAGENT-920）。
func TestEchoUserOrCompanyAuth(t *testing.T) {
	mark := func(name string) echo.MiddlewareFunc {
		return func(next echo.HandlerFunc) echo.HandlerFunc {
			return func(c echo.Context) error {
				c.Response().Header().Set("X-Via", name)
				return next(c)
			}
		}
	}
	tests := []struct {
		name    string
		headers map[string]string
		want    string
	}{
		{"学生トークンなら学生の認証", map[string]string{"X-User-Token": "u"}, "user"},
		{"両方あれば学生を優先", map[string]string{"X-User-Token": "u", "X-Company-User-Token": "c"}, "user"},
		{"企業トークンだけなら企業の認証", map[string]string{"X-Company-User-Token": "c"}, "company"},
		{"どちらも無ければ企業の認証（401 を返す側）", nil, "company"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := echo.New()
			e.GET("/t", func(c echo.Context) error { return c.NoContent(http.StatusOK) }, echoUserOrCompanyAuth(mark("user"), mark("company")))
			req := httptest.NewRequest(http.MethodGet, "/t", nil)
			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if got := rec.Header().Get("X-Via"); got != tt.want {
				t.Errorf("通った認証 = %q, want %q", got, tt.want)
			}
		})
	}
}

// 実際の認証を組み合わせたとき、トークンが無ければ 401 になる。
func TestTechnologyRoutesRequireAuth(t *testing.T) {
	e := echo.New()
	SetupTechnologyRoutes(e.Group("/api"), nil, "user-secret", nil, nil, "company-secret", nil)
	for _, r := range []struct{ method, path string }{
		{http.MethodGet, "/api/technologies"},
		{http.MethodGet, "/api/users/me/technologies"},
		{http.MethodPut, "/api/users/me/technologies"},
	} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(r.method, r.path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s = %d, want 401", r.method, r.path, rec.Code)
		}
	}
}

package routes_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"Backend/internal/middleware"
	"Backend/internal/routes"
	"Backend/internal/services/auth"

	"github.com/labstack/echo/v4"
)

type jwtRevokeGuard struct {
	notBefore *time.Time
}

func (g jwtRevokeGuard) EnsureActiveUser(uint) error { return nil }

func (g jwtRevokeGuard) EnsureUserJWTNotRevoked(_ uint, issuedAt time.Time) error {
	if g.notBefore != nil && issuedAt.Before(*g.notBefore) {
		return auth.ErrUserJWTRevoked
	}
	return nil
}

func TestEchoUserAuth_RejectsRevokedUserJWT(t *testing.T) {
	token, err := middleware.GenerateJWT(9, "u@example.com", testUserSecret)
	if err != nil {
		t.Fatal(err)
	}
	_, _, issuedAt, err := middleware.ParseJWTWithIssuedAt(token, testUserSecret)
	if err != nil {
		t.Fatal(err)
	}

	revokedAfter := issuedAt.Add(time.Millisecond)
	e := echo.New()
	e.GET("/me", func(c echo.Context) error {
		return c.NoContent(http.StatusOK)
	}, routes.EchoUserAuth(testUserSecret, jwtRevokeGuard{notBefore: &revokedAfter}))

	req := httptest.NewRequest(http.MethodGet, "/me", nil)
	req.Header.Set("X-User-Token", token)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestEchoUserAuth_AllowsJWTAfterRevokeBoundary(t *testing.T) {
	token, err := middleware.GenerateJWT(9, "u@example.com", testUserSecret)
	if err != nil {
		t.Fatal(err)
	}
	_, _, issuedAt, err := middleware.ParseJWTWithIssuedAt(token, testUserSecret)
	if err != nil {
		t.Fatal(err)
	}
	before := issuedAt.Add(-time.Second)

	e := echo.New()
	e.GET("/me", func(c echo.Context) error {
		id, ok := middleware.UserIDFromContext(c.Request().Context())
		if !ok || id != 9 {
			t.Fatalf("user id = %d ok=%v", id, ok)
		}
		return c.NoContent(http.StatusOK)
	}, routes.EchoUserAuth(testUserSecret, jwtRevokeGuard{notBefore: &before}))

	req := httptest.NewRequest(http.MethodGet, "/me", nil)
	req.Header.Set("X-User-Token", token)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

package routes

import (
	authcontrollers "Backend/internal/controllers/auth"
	companycontrollers "Backend/internal/controllers/company"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/terms"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

type termsTestStore struct {
	savedID uint
	saved   terms.Versions
}

const termsTestSecret = "local-terms-test"

func (s *termsTestStore) NeedsConsent(_ context.Context, subject string, id uint, versions terms.Versions, _ bool) (bool, error) {
	return subject != models.TermsSubjectUser || s.savedID != id || s.saved != versions, nil
}

func (s *termsTestStore) Record(_ context.Context, subject string, id uint, versions terms.Versions) error {
	s.savedID, s.saved = id, versions
	return nil
}

func TestTermsGateAllowsReconsentAndBlocksProtectedAPI(t *testing.T) {
	e := echo.New()
	e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
	api := e.Group("/api")
	store := &termsTestStore{savedID: 9, saved: terms.Versions{Terms: "2026-12-15", Privacy: terms.PrivacyVersion}}
	policy := terms.NewPolicy("2026-12-16", "テスト本文", true)
	SetupTermsRoutes(api, policy, store, termsTestSecret, nil, nil, "", nil)
	api.Group("/student", EchoUserAuth(termsTestSecret, nil)).GET("/home", func(c echo.Context) error {
		return c.NoContent(http.StatusNoContent)
	})
	api.POST("/contact", func(c echo.Context) error {
		if id, ok := middleware.UserIDFromContext(c.Request().Context()); !ok || id != 9 {
			t.Fatalf("問い合わせの本人情報が引き継がれなかった: %d", id)
		}
		return c.NoContent(http.StatusNoContent)
	}, EchoOptionalUserAuth(termsTestSecret, nil))
	token, err := middleware.GenerateJWT(9, "user@example.invalid", termsTestSecret)
	if err != nil {
		t.Fatal(err)
	}
	const accepted = `{"terms_version":"2026-12-16","privacy_version":"2026-12-17","subject_id":1234}`
	for _, tc := range []struct {
		method string
		path   string
		body   string
		auth   bool
		status int
		text   string
	}{
		{http.MethodGet, "/api/terms/current", "", false, 200, `"registration_required":true`},
		{http.MethodGet, "/api/terms/document", "", false, 200, "テスト本文"},
		{http.MethodPost, termsConsentPath, accepted, false, 401, ""},
		{http.MethodGet, "/api/student/home", "", true, 403, "TERMS_CONSENT_REQUIRED"},
		{http.MethodPost, "/api/contact", "", true, 204, ""},
		{http.MethodGet, termsStatusPath, "", true, 200, `"required":true`},
		{http.MethodPost, termsConsentPath, strings.Replace(accepted, "2026-12-16", "2026-12-15", 1), true, 409, ""},
		{http.MethodPost, termsConsentPath, accepted, true, 204, ""},
		{http.MethodGet, termsStatusPath, "", true, 200, `"required":false`},
		{http.MethodGet, "/api/student/home", "", true, 204, ""},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		if tc.auth {
			req.Header.Set("X-User-Token", token)
		}
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		e.ServeHTTP(res, req)
		if res.Code != tc.status || !strings.Contains(res.Body.String(), tc.text) {
			t.Fatalf("%s %s: got %d %s, want %d and %q", tc.method, tc.path, res.Code, res.Body, tc.status, tc.text)
		}
	}
	if store.savedID != 9 {
		t.Fatalf("consent subject = %d, want JWT subject 9", store.savedID)
	}
}

func TestRegistrationEndpointsRejectMissingOrStaleConsentBeforeRegistration(t *testing.T) {
	e := echo.New()
	e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
	e.Validator = termsPassValidator{}
	api := e.Group("/api")
	SetupTermsRoutes(api, terms.NewPolicy("2026-12-16", "テスト本文", false), nil, "", nil, nil, "", nil)
	student := &authcontrollers.AuthController{}
	company := companycontrollers.NewCompanyAuthController(nil)
	api.Group("/auth").POST("/register", student.Register)
	api.Group("/company-auth").POST("/register", company.Register)
	api.Group("/company-auth").POST("/accept-invite", company.AcceptInvite)

	for _, path := range []string{"/api/auth/register", "/api/company-auth/register", "/api/company-auth/accept-invite"} {
		for _, body := range []string{`{}`, `{"terms_version":"2026-12-15","privacy_version":"2026-12-17"}`} {
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			res := httptest.NewRecorder()
			e.ServeHTTP(res, req)
			if res.Code != 400 || !strings.Contains(res.Body.String(), "TERMS_VERSIONS_REQUIRED") {
				t.Fatalf("%s %s: %d %s", path, body, res.Code, res.Body)
			}
		}
	}
}

type termsPassValidator struct{}

func (termsPassValidator) Validate(any) error { return nil }

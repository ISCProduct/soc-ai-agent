package routes

import (
	authcontrollers "Backend/internal/controllers/auth"
	companycontrollers "Backend/internal/controllers/company"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/services/companyauth"
	"Backend/internal/terms"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/labstack/echo/v4"
)

type termsTestStore struct {
	savedID      uint
	saved        terms.Versions
	savedSubject string
	statusErr    error
	recordErr    error
}

const termsTestSecret = "local-terms-test"

func (s *termsTestStore) NeedsConsent(_ context.Context, subject string, id uint, versions terms.Versions, _ bool) (bool, error) {
	return s.savedSubject != subject || s.savedID != id || s.saved != versions, s.statusErr
}

func (s *termsTestStore) Record(_ context.Context, subject string, id uint, versions terms.Versions) error {
	if s.recordErr != nil {
		return s.recordErr
	}
	s.savedID, s.saved, s.savedSubject = id, versions, subject
	return nil
}

func TestTermsGateAllowsReconsentAndBlocksProtectedAPI(t *testing.T) {
	e := echo.New()
	e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
	api := e.Group("/api")
	store := &termsTestStore{savedID: 9, savedSubject: models.TermsSubjectUser, saved: terms.Versions{Terms: "2026-12-15", Privacy: terms.PrivacyVersion}}
	policy := terms.NewPolicy("2026-12-16", "テスト本文", true)
	api.Group("/student", EchoUserAuth(termsTestSecret, nil)).GET("/home", func(c echo.Context) error {
		return c.NoContent(http.StatusNoContent)
	})
	// 規約のルートより先に追加された保護 API にも判定が適用される。
	SetupTermsRoutes(e, api, policy, store, termsTestSecret, nil, nil, "", nil)
	protected := api.Group("", EchoUserAuth(termsTestSecret, nil))
	protected.DELETE("/auth/account", func(c echo.Context) error { return c.NoContent(http.StatusNoContent) })
	protected.DELETE("/users/me", func(c echo.Context) error { return c.NoContent(http.StatusNoContent) })
	protected.GET("/user/training-consent", func(c echo.Context) error { return c.NoContent(http.StatusNoContent) })
	protected.PUT("/user/training-consent", func(c echo.Context) error {
		var input struct {
			AllowTrainingUse *bool `json:"allow_training_use"`
		}
		if err := c.Bind(&input); err != nil || input.AllowTrainingUse == nil {
			t.Fatalf("handler could not read training consent: %v", err)
		}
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
		{http.MethodDelete, "/api/auth/account", "", false, 401, ""},
		{http.MethodDelete, "/api/auth/account", "", true, 204, ""},
		{http.MethodDelete, "/api/users/me", "", true, 204, ""},
		{http.MethodGet, "/api/user/training-consent", "", true, 204, ""},
		{http.MethodPut, "/api/user/training-consent", `{"allow_training_use":false}`, false, 401, ""},
		{http.MethodPut, "/api/user/training-consent", `{"allow_training_use":false}`, true, 204, ""},
		{http.MethodPut, "/api/user/training-consent", `{"allow_training_use":true}`, true, 403, "TERMS_CONSENT_REQUIRED"},
		{http.MethodPut, "/api/user/training-consent", `{"allow_training_use":null}`, true, 403, "TERMS_CONSENT_REQUIRED"},
		{http.MethodPut, "/api/user/training-consent", `{"allow_training_use":false,"allow_training_use":true}`, true, 403, "TERMS_CONSENT_REQUIRED"},
		{http.MethodPost, "/api/contact", "", true, 204, ""},
		{http.MethodGet, termsStatusPath, "", true, 200, `"required":true`},
		{http.MethodPost, termsConsentPath, strings.Replace(accepted, "2026-12-16", "2026-12-15", 1), true, 409, ""},
		{http.MethodPost, termsConsentPath, accepted, true, 204, ""},
		{http.MethodGet, termsStatusPath, "", true, 200, `"required":false`},
		{http.MethodGet, "/api/student/home", "", true, 204, ""},
		{http.MethodPut, "/api/user/training-consent", `{"allow_training_use":true}`, true, 204, ""},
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

func TestTermsRouteFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		method string
		path   string
		store  termsTestStore
		status int
	}{
		{"status unavailable", http.MethodGet, termsStatusPath, termsTestStore{statusErr: errors.New("status failed")}, 503},
		{"ineligible", http.MethodPost, termsConsentPath, termsTestStore{recordErr: repositories.ErrTermsSubjectIneligible}, 403},
		{"record failed", http.MethodPost, termsConsentPath, termsTestStore{recordErr: errors.New("write failed")}, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := echo.New()
			e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
			SetupTermsRoutes(e, e.Group("/api"), terms.NewPolicy("2026-12-16", "テスト本文", true), &tc.store, termsTestSecret, nil, nil, "", nil)
			token, err := middleware.GenerateJWT(9, "user@example.invalid", termsTestSecret)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{"terms_version":"2026-12-16","privacy_version":"2026-12-17"}`))
			req.Header.Set("X-User-Token", token)
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			res := httptest.NewRecorder()
			e.ServeHTTP(res, req)
			if res.Code != tc.status {
				t.Fatalf("got %d %s, want %d", res.Code, res.Body, tc.status)
			}
		})
	}
}

func TestTermsCompanyGate(t *testing.T) {
	e := echo.New()
	e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
	api := e.Group("/api")
	users, mock := newCompanyUserRepoMock(t)
	store := &termsTestStore{}
	policy := terms.NewPolicy("2026-12-21", "テスト本文", true)
	SetupTermsRoutes(e, api, policy, store, "", nil, nil, testCompanySecret, users)
	api.Group("/company-portal", EchoCompanyAuth(testCompanySecret, users)).GET("/students", func(c echo.Context) error { return c.NoContent(204) })
	token := validCompanyToken(t)
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{http.MethodGet, "/api/company-portal/students", "", 403},
		{http.MethodGet, termsStatusPath, "", 200},
		{http.MethodPost, termsConsentPath, `{"terms_version":"2026-12-21","privacy_version":"2026-12-17"}`, 204},
		{http.MethodGet, "/api/company-portal/students", "", 204},
	} {
		mock.ExpectQuery("SELECT \\* FROM `company_users`").WillReturnRows(sqlmock.NewRows([]string{"id", "company_id", "email", "password"}).AddRow(1, 10, "hr@example.com", "hashed"))
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("X-Company-User-Token", token)
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		res := httptest.NewRecorder()
		e.ServeHTTP(res, req)
		if res.Code != tc.status {
			t.Fatalf("%s %s: %d %s, want %d", tc.method, tc.path, res.Code, res.Body, tc.status)
		}
	}
	if store.savedSubject != models.TermsSubjectCompanyUser || store.savedID != 1 || store.saved != policy.Versions {
		t.Fatal("企業担当者の同意が保存されていない")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCompanyRegistrationEndpointAcceptsCurrentTerms(t *testing.T) {
	users, mock := newCompanyUserRepoMock(t)
	policy := terms.NewPolicy("2026-12-21", "テスト本文", false)
	service := companyauth.NewCompanyUserService(nil, users, nil, nil, testCompanySecret)
	controller := companycontrollers.NewCompanyAuthController(service, policy)
	e := echo.New()
	e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
	e.POST("/api/company-auth/register", controller.Register)
	mock.ExpectQuery("SELECT \\* FROM `company_users`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `companies`").WillReturnResult(sqlmock.NewResult(10, 1))
	mock.ExpectExec("INSERT INTO `company_users`").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO `terms_consents`").WithArgs(
		models.TermsSubjectCompanyUser, uint(1), "terms", policy.Terms, sqlmock.AnyArg(),
		models.TermsSubjectCompanyUser, uint(1), "privacy", policy.Privacy, sqlmock.AnyArg(),
	).WillReturnResult(sqlmock.NewResult(1, 2))
	mock.ExpectCommit()
	req := httptest.NewRequest(http.MethodPost, "/api/company-auth/register", strings.NewReader(`{"company_name":"Test","email":"hr@example.com","name":"HR","password":"password123","terms_version":"2026-12-21","privacy_version":"2026-12-17"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	res := httptest.NewRecorder()
	e.ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("got %d %s", res.Code, res.Body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCompanyInviteEndpointAcceptsCurrentTerms(t *testing.T) {
	users, mock := newCompanyUserRepoMock(t)
	policy := terms.NewPolicy("2026-12-21", "テスト本文", false)
	service := companyauth.NewCompanyUserService(nil, users, nil, nil, testCompanySecret)
	controller := companycontrollers.NewCompanyAuthController(service, policy)
	e := echo.New()
	e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
	e.POST("/api/company-auth/accept-invite", controller.AcceptInvite)
	mock.ExpectQuery("SELECT \\* FROM `company_users`").WillReturnRows(sqlmock.NewRows([]string{"id", "company_id", "email", "password"}).AddRow(1, 10, "hr@example.com", ""))
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `company_users` SET").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO `terms_consents`").WithArgs(
		models.TermsSubjectCompanyUser, uint(1), "terms", policy.Terms, sqlmock.AnyArg(),
		models.TermsSubjectCompanyUser, uint(1), "privacy", policy.Privacy, sqlmock.AnyArg(),
	).WillReturnResult(sqlmock.NewResult(1, 2))
	mock.ExpectCommit()
	req := httptest.NewRequest(http.MethodPost, "/api/company-auth/accept-invite", strings.NewReader(`{"token":"test-invitation-link","name":"HR","password":"password123","terms_version":"2026-12-21","privacy_version":"2026-12-17"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	res := httptest.NewRecorder()
	e.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("got %d %s", res.Code, res.Body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRegistrationEndpointsRejectMissingOrStaleConsentBeforeRegistration(t *testing.T) {
	e := echo.New()
	e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
	e.Validator = termsPassValidator{}
	api := e.Group("/api")
	policy := terms.NewPolicy("2026-12-16", "テスト本文", false)
	// 規約ルートが登録されていなくても、認証コントローラの登録判定は働く。
	student := authcontrollers.NewAuthController(nil, "", policy)
	company := companycontrollers.NewCompanyAuthController(nil, policy)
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

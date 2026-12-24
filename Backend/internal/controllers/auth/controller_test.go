package auth

import (
	"Backend/internal/terms"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/services/auth"
	"Backend/internal/services/interfaces"

	"github.com/labstack/echo/v4"
)

// ── モック ────────────────────────────────────────────────────────────────────

// authTestUserSecret はゲスト昇格のトークン検証に使うテスト用シークレット。
const authTestUserSecret = "test-user-secret"

type mockAuthService struct {
	interfaces.AuthService
	// promotedGuestUserID は Register に渡された昇格対象。
	// ボディではなくトークンから特定されていることの確認に使う。
	promotedGuestUserID   uint
	registerFn            func(req auth.RegisterRequest, tenantOrgID uint) (*auth.AuthResponse, error)
	loginFn               func(req auth.LoginRequest, tenantOrgID uint) (*auth.AuthResponse, error)
	getUserFn             func(userID uint) (*auth.AuthResponse, error)
	requestRegistrationFn func(email string) error
	validateRegTokenFn    func(token string) (string, error)
	updateProfileFn       func(req auth.UpdateProfileRequest) (*auth.AuthResponse, error)
	resetPasswordFn       func(token, pw string) error
	verifyEmailFn         func(token string) error
	createGuestFn         func(tenantOrgID uint) (*auth.AuthResponse, error)
	deleteAccountFn       func(userID uint) error
	resendVerificationFn  func(email string) error
}

func (m *mockAuthService) Register(req auth.RegisterRequest, tenantOrgID uint, promoteGuestUserID uint) (*auth.AuthResponse, error) {
	m.promotedGuestUserID = promoteGuestUserID
	return m.registerFn(req, tenantOrgID)
}
func (m *mockAuthService) Login(req auth.LoginRequest, tenantOrgID uint) (*auth.AuthResponse, error) {
	return m.loginFn(req, tenantOrgID)
}
func (m *mockAuthService) GetUser(userID uint) (*auth.AuthResponse, error) {
	return m.getUserFn(userID)
}
func (m *mockAuthService) RequestRegistration(email string) error {
	return m.requestRegistrationFn(email)
}
func (m *mockAuthService) ValidateRegistrationToken(token string) (string, error) {
	return m.validateRegTokenFn(token)
}
func (m *mockAuthService) UpdateProfile(req auth.UpdateProfileRequest) (*auth.AuthResponse, error) {
	return m.updateProfileFn(req)
}
func (m *mockAuthService) ResetPassword(token, pw string) error {
	return m.resetPasswordFn(token, pw)
}
func (m *mockAuthService) VerifyEmail(token string) error {
	return m.verifyEmailFn(token)
}
func (m *mockAuthService) CreateGuestUser(tenantOrgID uint) (*auth.AuthResponse, error) {
	return m.createGuestFn(tenantOrgID)
}
func (m *mockAuthService) DeleteAccount(userID uint) error {
	return m.deleteAccountFn(userID)
}
func (m *mockAuthService) RequestPasswordReset(_ string) error { return nil }
func (m *mockAuthService) ResendVerificationEmail(email string) error {
	return m.resendVerificationFn(email)
}

// ── テスト共通セットアップ ─────────────────────────────────────────────────────

// newAuthTestServer はルート登録済みのEchoと記録済みレスポンスを返すヘルパー。
// e.ServeHTTP 経由で呼ぶことでカスタムエラーハンドラーが必ず通る。
func newAuthTestServer(svc interfaces.AuthService) (*echo.Echo, *AuthController) {
	e := echo.New()
	e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
	e.Validator = middleware.NewCustomValidator()
	ctrl := NewAuthController(svc, authTestUserSecret, terms.Policy{})
	return e, ctrl
}

func servePost(e *echo.Echo, path, body string, handler echo.HandlerFunc) *httptest.ResponseRecorder {
	e.POST(path, handler)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func serveGet(e *echo.Echo, path string, handler echo.HandlerFunc) *httptest.ResponseRecorder {
	e.GET(path, handler)
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func serveDelete(e *echo.Echo, path string, handler echo.HandlerFunc) *httptest.ResponseRecorder {
	e.DELETE(path, handler)
	req := httptest.NewRequest(http.MethodDelete, path, nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func decodeAuthErrResp(t *testing.T, rec *httptest.ResponseRecorder) middleware.ErrorResponse {
	t.Helper()
	var resp middleware.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("JSONデコード失敗: %v (body=%s)", err, rec.Body.String())
	}
	return resp
}

// ── Register ──────────────────────────────────────────────────────────────────

func TestRegister_DuplicateEmail_ReturnsDuplicateEmailCode(t *testing.T) {
	svc := &mockAuthService{
		registerFn: func(_ auth.RegisterRequest, _ uint) (*auth.AuthResponse, error) {
			return nil, errors.New("email already exists")
		},
	}
	e, ctrl := newAuthTestServer(svc)
	rec := servePost(e, "/register", `{"email":"a@example.com","password":"password"}`, ctrl.Register)

	if rec.Code != http.StatusConflict {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusConflict)
	}
	resp := decodeAuthErrResp(t, rec)
	if resp.Code != httpapi.ErrCodeDuplicateEmail {
		t.Errorf("code = %q, want %q", resp.Code, httpapi.ErrCodeDuplicateEmail)
	}
}

func TestRegister_InvalidBody_ReturnsValidationError(t *testing.T) {
	svc := &mockAuthService{}
	e, ctrl := newAuthTestServer(svc)
	rec := servePost(e, "/register", `{invalid json`, ctrl.Register)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	resp := decodeAuthErrResp(t, rec)
	if resp.Code != httpapi.ErrCodeValidationError {
		t.Errorf("code = %q, want %q", resp.Code, httpapi.ErrCodeValidationError)
	}
}

func TestRegister_OtherError_ReturnsValidationError(t *testing.T) {
	svc := &mockAuthService{
		registerFn: func(_ auth.RegisterRequest, _ uint) (*auth.AuthResponse, error) {
			return nil, errors.New("weak password")
		},
	}
	e, ctrl := newAuthTestServer(svc)
	rec := servePost(e, "/register", `{"email":"a@example.com","password":"password"}`, ctrl.Register)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	resp := decodeAuthErrResp(t, rec)
	if resp.Code != httpapi.ErrCodeValidationError {
		t.Errorf("code = %q, want %q", resp.Code, httpapi.ErrCodeValidationError)
	}
}

func TestRegister_Success(t *testing.T) {
	svc := &mockAuthService{
		registerFn: func(_ auth.RegisterRequest, _ uint) (*auth.AuthResponse, error) {
			return &auth.AuthResponse{}, nil
		},
	}
	e, ctrl := newAuthTestServer(svc)
	rec := servePost(e, "/register", `{"email":"a@example.com","password":"password"}`, ctrl.Register)

	if rec.Code != http.StatusCreated {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusCreated)
	}
}

// ── Login ─────────────────────────────────────────────────────────────────────

func TestLogin_InvalidCredentials_ReturnsUnauthorized(t *testing.T) {
	svc := &mockAuthService{
		loginFn: func(_ auth.LoginRequest, _ uint) (*auth.AuthResponse, error) {
			return nil, errors.New("invalid email or password")
		},
	}
	e, ctrl := newAuthTestServer(svc)
	rec := servePost(e, "/login", `{"email":"a@example.com","password":"wrong"}`, ctrl.Login)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	resp := decodeAuthErrResp(t, rec)
	if resp.Code != httpapi.ErrCodeUnauthorized {
		t.Errorf("code = %q, want %q", resp.Code, httpapi.ErrCodeUnauthorized)
	}
}

func TestLogin_EmailNotVerified_ReturnsForbidden(t *testing.T) {
	for _, msg := range []string{"email_not_verified", "re_verification_required"} {
		t.Run(msg, func(t *testing.T) {
			svc := &mockAuthService{
				loginFn: func(_ auth.LoginRequest, _ uint) (*auth.AuthResponse, error) {
					return nil, errors.New(msg)
				},
			}
			e, ctrl := newAuthTestServer(svc)
			rec := servePost(e, "/login", `{"email":"a@example.com","password":"pass"}`, ctrl.Login)

			if rec.Code != http.StatusForbidden {
				t.Errorf("msg=%q: status = %d, want %d", msg, rec.Code, http.StatusForbidden)
			}
			resp := decodeAuthErrResp(t, rec)
			if resp.Code != httpapi.ErrCodeForbidden {
				t.Errorf("msg=%q: code = %q, want %q", msg, resp.Code, httpapi.ErrCodeForbidden)
			}
		})
	}
}

func TestLogin_Success(t *testing.T) {
	svc := &mockAuthService{
		loginFn: func(_ auth.LoginRequest, _ uint) (*auth.AuthResponse, error) {
			return &auth.AuthResponse{}, nil
		},
	}
	e, ctrl := newAuthTestServer(svc)
	rec := servePost(e, "/login", `{"email":"a@example.com","password":"pass"}`, ctrl.Login)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}

// ── GetUser ───────────────────────────────────────────────────────────────────

func TestGetUser_Unauthorized_WhenNoUserIDInContext(t *testing.T) {
	svc := &mockAuthService{}
	e, ctrl := newAuthTestServer(svc)
	rec := serveGet(e, "/user", ctrl.GetUser)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	resp := decodeAuthErrResp(t, rec)
	if resp.Code != httpapi.ErrCodeUnauthorized {
		t.Errorf("code = %q, want %q", resp.Code, httpapi.ErrCodeUnauthorized)
	}
}

// ── RequestRegistration ───────────────────────────────────────────────────────

func TestRequestRegistration_DuplicateEmail(t *testing.T) {
	svc := &mockAuthService{
		requestRegistrationFn: func(_ string) error {
			return errors.New("email already exists")
		},
	}
	e, ctrl := newAuthTestServer(svc)
	rec := servePost(e, "/registration", `{"email":"a@example.com"}`, ctrl.RequestRegistration)

	if rec.Code != http.StatusConflict {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusConflict)
	}
	resp := decodeAuthErrResp(t, rec)
	if resp.Code != httpapi.ErrCodeDuplicateEmail {
		t.Errorf("code = %q, want %q", resp.Code, httpapi.ErrCodeDuplicateEmail)
	}
}

func TestRequestRegistration_InvalidBody(t *testing.T) {
	svc := &mockAuthService{}
	e, ctrl := newAuthTestServer(svc)
	rec := servePost(e, "/registration", `{bad`, ctrl.RequestRegistration)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	resp := decodeAuthErrResp(t, rec)
	if resp.Code != httpapi.ErrCodeValidationError {
		t.Errorf("code = %q, want %q", resp.Code, httpapi.ErrCodeValidationError)
	}
}

// ── VerifyRegistration ────────────────────────────────────────────────────────

func TestVerifyRegistration_MissingToken(t *testing.T) {
	svc := &mockAuthService{}
	e, ctrl := newAuthTestServer(svc)
	rec := serveGet(e, "/verify", ctrl.VerifyRegistration)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	resp := decodeAuthErrResp(t, rec)
	if resp.Code != httpapi.ErrCodeValidationError {
		t.Errorf("code = %q, want %q", resp.Code, httpapi.ErrCodeValidationError)
	}
}

func TestVerifyRegistration_JSONBody(t *testing.T) {
	svc := &mockAuthService{
		validateRegTokenFn: func(token string) (string, error) {
			if token != "valid-token" {
				t.Errorf("token = %q, want valid-token", token)
			}
			return "user@example.com", nil
		},
	}
	e, ctrl := newAuthTestServer(svc)
	rec := servePost(e, "/verify", `{"token":"valid-token"}`, ctrl.VerifyRegistration)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var resp map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json: %v", err)
	}
	if resp["email"] != "user@example.com" {
		t.Errorf("email = %q, want user@example.com", resp["email"])
	}
}

// ── ResetPassword ─────────────────────────────────────────────────────────────

func TestResetPassword_InvalidToken_ReturnsValidationError(t *testing.T) {
	svc := &mockAuthService{
		resetPasswordFn: func(_, _ string) error {
			return auth.ErrPasswordResetTokenInvalid
		},
	}
	e, ctrl := newAuthTestServer(svc)
	rec := servePost(e, "/reset", `{"token":"bad","password":"newpass"}`, ctrl.ResetPassword)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	resp := decodeAuthErrResp(t, rec)
	if resp.Code != httpapi.ErrCodeValidationError {
		t.Errorf("code = %q, want %q", resp.Code, httpapi.ErrCodeValidationError)
	}
}

// ── DeleteAccount ─────────────────────────────────────────────────────────────

func TestDeleteAccount_Unauthorized_WhenNoUserID(t *testing.T) {
	svc := &mockAuthService{}
	e, ctrl := newAuthTestServer(svc)
	rec := serveDelete(e, "/account", ctrl.DeleteAccount)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	resp := decodeAuthErrResp(t, rec)
	if resp.Code != httpapi.ErrCodeUnauthorized {
		t.Errorf("code = %q, want %q", resp.Code, httpapi.ErrCodeUnauthorized)
	}
}

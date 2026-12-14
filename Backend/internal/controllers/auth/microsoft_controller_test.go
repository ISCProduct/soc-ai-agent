package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"Backend/internal/middleware"
	"Backend/internal/models"
	authsvc "Backend/internal/services/auth"
	"Backend/internal/services/oauth"

	"github.com/labstack/echo/v4"
)

// msLoginerStub は Microsoft でのログインのサービス（SOCAIAGENT-985）。
type msLoginerStub struct {
	available bool
	orgs      map[string]*models.Organization // メール → 学園（方式が Microsoft で有効なものだけ）
	resp      *authsvc.AuthResponse
	err       error
	// 受け取った値
	gotVerifier, gotNonce, gotEmail string
}

func (m *msLoginerStub) MicrosoftAvailable() bool { return m.available }
func (m *msLoginerStub) MicrosoftOrganizationForEmail(_ context.Context, email string) (*models.Organization, error) {
	return m.orgs[strings.ToLower(email)], nil
}
func (m *msLoginerStub) MicrosoftAuthURL(state, verifier, nonce, email string) string {
	m.gotVerifier, m.gotNonce, m.gotEmail = verifier, nonce, email
	return "https://login.example.test/authorize?state=" + url.QueryEscape(state)
}
func (m *msLoginerStub) HandleMicrosoftCallback(_ context.Context, _, verifier, nonce string, _ uint) (*authsvc.AuthResponse, error) {
	m.gotVerifier, m.gotNonce = verifier, nonce
	return m.resp, m.err
}

func newMSTestController(m *msLoginerStub) *OAuthController {
	c := NewOAuthController(nil, nil, authsvc.NewOAuthCodeStore(nil))
	c.SetMicrosoft(m)
	return c
}

func msOrgA() map[string]*models.Organization {
	return map[string]*models.Organization{"s1@a.example.ac.jp": {ID: 3, LoginMethod: models.OrgLoginMicrosoft}}
}

func TestMicrosoftLogin(t *testing.T) {
	tests := []struct {
		name      string
		stub      *msLoginerStub
		query     string
		wantError string // 空なら Entra へ送る
	}{
		{"Microsoft の設定が無い環境では送らない", &msLoginerStub{available: false, orgs: msOrgA()}, "?email=s1@a.example.ac.jp", "microsoft_unavailable"},
		{"方式が Microsoft の学園のアドレスでなければ送らない", &msLoginerStub{available: true, orgs: msOrgA()}, "?email=s1@other.example.com", "microsoft_unavailable"},
		{"学園のアドレスなら Entra へ送る", &msLoginerStub{available: true, orgs: msOrgA()}, "?email=s1@a.example.ac.jp&bind=" + strings.Repeat("b", 43), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := echo.New()
			e.GET("/api/auth/microsoft", newMSTestController(tt.stub).MicrosoftLogin)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/microsoft"+tt.query, nil))
			loc, _ := url.Parse(rec.Header().Get("Location"))
			if tt.wantError != "" {
				if loc.Path != "/login" || loc.Query().Get("error") != tt.wantError {
					t.Fatalf("Location = %s", loc)
				}
				return
			}
			if loc.Host != "login.example.test" {
				t.Fatalf("Location = %s", loc)
			}
			cookies := map[string]string{}
			for _, ck := range rec.Result().Cookies() {
				cookies[ck.Name] = ck.Value
				if !ck.HttpOnly {
					t.Errorf("cookie %s が HttpOnly でない", ck.Name)
				}
			}
			if cookies["oauth_pkce_verifier"] != tt.stub.gotVerifier || len(tt.stub.gotVerifier) != 43 {
				t.Fatalf("PKCE の verifier を Cookie に入れていない: %v", cookies)
			}
			if cookies["oauth_nonce"] != tt.stub.gotNonce || len(tt.stub.gotNonce) != 43 || tt.stub.gotNonce == tt.stub.gotVerifier {
				t.Fatalf("nonce を Cookie に入れていない: %v", cookies)
			}
			if cookies["oauth_state"] == "" || cookies["oauth_bind"] == "" {
				t.Fatalf("state・bind の Cookie が無い: %v", cookies)
			}
		})
	}
}

// microsoftCallbackRequest は開始で入れた Cookie（state・verifier・nonce・bind）を持つコールバックの要求を作る。
func microsoftCallbackRequest(t *testing.T, query string, withCookies bool) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/auth/microsoft/callback"+query, nil)
	if !withCookies {
		return req
	}
	rec := httptest.NewRecorder()
	state, err := middleware.GenerateOAuthState(rec)
	if err != nil {
		t.Fatal(err)
	}
	middleware.SetOAuthPKCEVerifier(rec, strings.Repeat("v", 43))
	middleware.SetOAuthNonce(rec, strings.Repeat("n", 43))
	middleware.SetOAuthBind(rec, strings.Repeat("b", 43))
	for _, ck := range rec.Result().Cookies() {
		req.AddCookie(ck)
	}
	q := req.URL.Query()
	if q.Get("state") == "" {
		q.Set("state", state)
	}
	req.URL.RawQuery = q.Encode()
	return req
}

func TestMicrosoftCallback(t *testing.T) {
	ok := &authsvc.AuthResponse{UserID: 100, Email: "s1@a.example.ac.jp", OAuthProvider: "microsoft"}
	tests := []struct {
		name        string
		stub        *msLoginerStub
		query       string
		withCookies bool
		wantError   string // 空なら FE の /auth/callback へ
	}{
		{"成功すれば短命コードで FE へ戻す", &msLoginerStub{available: true, resp: ok}, "?code=c", true, ""},
		{"state の Cookie が無ければ失敗", &msLoginerStub{available: true, resp: ok}, "?code=c&state=x", false, "auth_failed"},
		{"state が違えば失敗", &msLoginerStub{available: true, resp: ok}, "?code=c&state=forged", true, "auth_failed"},
		{"コードが無ければ失敗（同意を拒んだなど）", &msLoginerStub{available: true, resp: ok}, "?error=access_denied", true, "auth_failed"},
		{"許可外テナント", &msLoginerStub{available: true, err: oauth.ErrMicrosoftTenantNotAllowed}, "?code=c", true, "microsoft_tenant_not_allowed"},
		{"ドメイン違い", &msLoginerStub{available: true, err: oauth.ErrMicrosoftDomainNotAllowed}, "?code=c", true, "microsoft_domain_not_allowed"},
		{"既存のメール", &msLoginerStub{available: true, err: oauth.ErrOAuthEmailAccountExists}, "?code=c", true, "microsoft_account_exists"},
		{"サブドメインの学園と違う", &msLoginerStub{available: true, err: oauth.ErrMicrosoftTenantMismatch}, "?code=c", true, "microsoft_tenant_mismatch"},
		{"使えない", &msLoginerStub{available: true, err: oauth.ErrMicrosoftUnavailable}, "?code=c", true, "microsoft_unavailable"},
		{"ID トークンの検証の失敗", &msLoginerStub{available: true, err: oauth.ErrMicrosoftInvalidIDToken}, "?code=c", true, "auth_failed"},
		{"その他の失敗", &msLoginerStub{available: true, err: errors.New("boom")}, "?code=c", true, "auth_failed"},
		{"管理者の同意の戻りは完了を知らせる（tenant は使わない）", &msLoginerStub{available: true}, "?admin_consent=True&tenant=a4c016dc-3344-4772-a9f5-36f70ba1bfc0", false, "microsoft_admin_consent_done"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := echo.New()
			e.GET("/api/auth/microsoft/callback", newMSTestController(tt.stub).MicrosoftCallback)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, microsoftCallbackRequest(t, tt.query, tt.withCookies))
			loc, _ := url.Parse(rec.Header().Get("Location"))
			if tt.wantError != "" {
				if loc.Path != "/login" || loc.Query().Get("error") != tt.wantError {
					t.Fatalf("Location = %s, want error=%s", loc, tt.wantError)
				}
				return
			}
			if loc.Path != "/auth/callback" || loc.Query().Get("provider") != "microsoft" || loc.Query().Get("code") == "" {
				t.Fatalf("Location = %s", loc)
			}
			if tt.stub.gotVerifier != strings.Repeat("v", 43) || tt.stub.gotNonce != strings.Repeat("n", 43) {
				t.Fatalf("Cookie の verifier・nonce を渡していない: %q %q", tt.stub.gotVerifier, tt.stub.gotNonce)
			}
		})
	}
}

func TestSchoolLoginLookup(t *testing.T) {
	samlCfg := &models.SchoolSAMLConfig{SchoolID: 7, Status: models.SAMLStatusEnabled, AllowedEmailDomains: "st.example.ac.jp", IdPDisplayName: "学校の Google"}
	tests := []struct {
		name       string
		ms         *msLoginerStub
		email      string
		wantStatus int
		want       map[string]any
	}{
		{"Microsoft の学園", &msLoginerStub{available: true, orgs: msOrgA()}, "s1@a.example.ac.jp", http.StatusOK, map[string]any{"method": "microsoft", "available": true}},
		{"Microsoft の設定が無い環境", &msLoginerStub{available: false, orgs: msOrgA()}, "s1@a.example.ac.jp", http.StatusOK, map[string]any{"method": "microsoft", "available": false}},
		{"学校の SAML", &msLoginerStub{available: true, orgs: msOrgA()}, "s1@st.example.ac.jp", http.StatusOK, map[string]any{"method": "saml", "school_id": float64(7), "idp_display_name": "学校の Google"}},
		{"どちらでもない", &msLoginerStub{available: true, orgs: msOrgA()}, "s1@other.example.com", http.StatusNotFound, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfgs := &samlCfgRepoStub{saved: samlCfg}
			c := newSAMLTestController(cfgs)
			c.oauth.SetMicrosoft(tt.ms)
			e := echo.New()
			e.GET("/api/auth/school-login/lookup", c.SchoolLoginLookup)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/school-login/lookup?email="+url.QueryEscape(tt.email), nil))
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
			}
			if tt.want == nil {
				return
			}
			var got map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			for k, v := range tt.want {
				if got[k] != v {
					t.Errorf("%s = %v, want %v (%s)", k, got[k], v, rec.Body.String())
				}
			}
		})
	}
}

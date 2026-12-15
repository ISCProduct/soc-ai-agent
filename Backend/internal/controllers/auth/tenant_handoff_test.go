package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	authsvc "Backend/internal/services/auth"
	"Backend/internal/services/tenantbinding"

	"github.com/labstack/echo/v4"
)

// SOCAIAGENT-988: ルートでのログインを、使い捨てコードで学園のサブドメインへ受け渡す。

const handoffVerifier = "verifier-made-on-the-root-host"

func handoffResp() *authsvc.AuthResponse {
	return &authsvc.AuthResponse{UserID: 7, Email: "s@a.example.ac.jp", Name: "学生", UserToken: "user-jwt", RefreshToken: "refresh"}
}

func TestLogin_TenantHandoff(t *testing.T) {
	t.Setenv("APP_URL", "https://shukatsu-ai.jp")
	bind := authsvc.OAuthBindHash(handoffVerifier)
	tests := []struct {
		name       string
		bind       string
		resp       *authsvc.AuthResponse
		err        *tenantbinding.RedirectError
		wantStatus int
		wantPrefix string // redirect_url の先頭
	}{
		{name: "照合値あり → 学園の /auth/callback へコード付きで", bind: bind, resp: handoffResp(), err: &tenantbinding.RedirectError{Slug: "a"},
			wantStatus: http.StatusConflict, wantPrefix: "https://a.shukatsu-ai.jp/auth/callback?provider=password&code="},
		{name: "照合値なし（サービスは認証情報を返さない）→ 従来どおり学園のログイン画面", resp: nil, err: &tenantbinding.RedirectError{Slug: "a"},
			wantStatus: http.StatusConflict, wantPrefix: "https://a.shukatsu-ai.jp/login?reason=tenant_redirect"},
		{name: "照合値の形式が違う → 従来どおり学園のログイン画面", bind: "short", resp: handoffResp(), err: &tenantbinding.RedirectError{Slug: "a"},
			wantStatus: http.StatusConflict, wantPrefix: "https://a.shukatsu-ai.jp/login?reason=tenant_redirect"},
		{name: "拒否（別の学園）は従来どおり", bind: bind, err: &tenantbinding.RedirectError{Slug: "a", Mismatch: true, Reason: tenantbinding.ReasonOtherSchool},
			wantStatus: http.StatusForbidden, wantPrefix: "https://a.shukatsu-ai.jp/login"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &mockAuthService{loginFn: func(req authsvc.LoginRequest, _ uint) (*authsvc.AuthResponse, error) {
				if req.HandoffBind != tt.bind {
					t.Fatalf("handoff_bind = %q, want %q", req.HandoffBind, tt.bind)
				}
				return tt.resp, tt.err
			}}
			e, ctrl := newAuthTestServer(svc)
			codes := authsvc.NewOAuthCodeStore(nil)
			ctrl.SetOAuthCodeStore(codes)
			body, _ := json.Marshal(map[string]string{"email": "s@a.example.ac.jp", "password": "pw", "handoff_bind": tt.bind})
			rec := servePost(e, "/api/auth/login", string(body), ctrl.Login)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d body=%s", rec.Code, rec.Body)
			}
			if strings.Contains(rec.Body.String(), "user-jwt") || strings.Contains(rec.Body.String(), "refresh") {
				t.Fatal("ルートの応答にトークンが載っている")
			}
			if c := rec.Result().Cookies(); len(c) != 0 {
				t.Fatalf("ルートでセッションの Cookie を出している: %v", c)
			}
			var got map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(got["redirect_url"], tt.wantPrefix) {
				t.Fatalf("redirect_url = %q, want prefix %q", got["redirect_url"], tt.wantPrefix)
			}
			if !strings.Contains(tt.wantPrefix, "code=") {
				return
			}
			u, _ := url.Parse(got["redirect_url"])
			if u.Query().Get("handoff") != "1" {
				t.Fatalf("受け渡しの印（handoff=1）が無い: %s", u)
			}
			code := u.Query().Get("code")
			if _, err := codes.Redeem(context.Background(), code, "other-browser"); err == nil {
				t.Fatal("別のブラウザの verifier で交換できてはいけない")
			}
			// 照合値が違っても消費される（総当たりは1回で終わる）ので、正しい verifier 用にもう一度出す
			rec = servePost(e, "/api/auth/login2", string(body), ctrl.Login)
			_ = json.Unmarshal(rec.Body.Bytes(), &got)
			u, _ = url.Parse(got["redirect_url"])
			payload, err := codes.Redeem(context.Background(), u.Query().Get("code"), handoffVerifier)
			if err != nil {
				t.Fatalf("redeem: %v", err)
			}
			var auth authsvc.AuthResponse
			if err := json.Unmarshal(payload, &auth); err != nil || auth.UserToken != "user-jwt" || auth.UserID != 7 {
				t.Fatalf("payload = %s", payload)
			}
		})
	}
}

// handoffOAuthService は学園への案内（認証情報つき）か拒否を返す。
type handoffOAuthService struct {
	fakeOAuthService
	err error
}

func (s handoffOAuthService) HandleGoogleCallback(context.Context, string, uint) (*authsvc.AuthResponse, error) {
	if tenantbinding.IsHandoff(s.err) {
		return handoffResp(), s.err
	}
	return nil, s.err
}

// googleCallbackWith は開始（query 付き）→ プロバイダから戻る、を1往復して Location を返す。
func googleCallbackWith(t *testing.T, c *OAuthController, query url.Values) *url.URL {
	t.Helper()
	e := echo.New()
	startRec := httptest.NewRecorder()
	if err := c.GoogleLogin(e.NewContext(httptest.NewRequest(http.MethodGet, "/api/auth/google?"+query.Encode(), nil), startRec)); err != nil {
		t.Fatal(err)
	}
	loc, _ := url.Parse(startRec.Header().Get("Location"))
	cbReq := httptest.NewRequest(http.MethodGet, "/api/auth/google/callback?code=provider-code&state="+url.QueryEscape(loc.Query().Get("state")), nil)
	for _, ck := range startRec.Result().Cookies() {
		cbReq.AddCookie(ck)
	}
	cbRec := httptest.NewRecorder()
	if err := c.GoogleCallback(e.NewContext(cbReq, cbRec)); err != nil {
		t.Fatal(err)
	}
	got, _ := url.Parse(cbRec.Header().Get("Location"))
	return got
}

func TestOAuthCallback_TenantHandoff(t *testing.T) {
	t.Setenv("OAUTH_STATE_SECRET", "test-secret")
	t.Setenv("APP_URL", "https://app.example")
	bind := authsvc.OAuthBindHash(handoffVerifier)
	tests := []struct {
		name     string
		err      error
		handoff  bool
		want     string // Location（code は除く）
		wantCode bool
	}{
		{name: "学園への案内・ルートで照合値の Cookie を置けた → 学園の /auth/callback へコード付きで", err: &tenantbinding.RedirectError{Slug: "a"}, handoff: true,
			want: "https://a.app.example/auth/callback?handoff=1&provider=google", wantCode: true},
		{name: "学園への案内・照合値の Cookie を置けなかった（localhost など）→ 従来どおり学園のログイン画面", err: &tenantbinding.RedirectError{Slug: "a"},
			want: "https://a.app.example/login?reason=tenant_redirect"},
		{name: "拒否（別の学園）は従来どおり", err: &tenantbinding.RedirectError{Slug: "a", Mismatch: true, Reason: tenantbinding.ReasonOtherSchool}, handoff: true,
			want: "https://a.app.example/login?reason=tenant_mismatch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewOAuthController(handoffOAuthService{err: tt.err}, nil, authsvc.NewOAuthCodeStore(nil))
			q := url.Values{"bind": {bind}}
			if tt.handoff {
				q.Set("handoff", "1")
			}
			loc := googleCallbackWith(t, c, q)
			code := loc.Query().Get("code")
			if strings.Contains(loc.String(), "user-jwt") {
				t.Fatal("URL にトークンが載っている")
			}
			if (code != "") != tt.wantCode {
				t.Fatalf("code の有無 = %v, want %v (%s)", code != "", tt.wantCode, loc)
			}
			q2 := loc.Query()
			q2.Del("code")
			loc.RawQuery = q2.Encode()
			if loc.String() != tt.want {
				t.Fatalf("Location = %q, want %q", loc.String(), tt.want)
			}
			if !tt.wantCode {
				return
			}
			payload, err := c.codes.Redeem(context.Background(), code, handoffVerifier)
			if err != nil || !strings.Contains(string(payload), "user-jwt") {
				t.Fatalf("redeem: %v %s", err, payload)
			}
		})
	}
}

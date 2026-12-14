package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"Backend/internal/services/tenantbinding"

	"github.com/labstack/echo/v4"
)

// SOCAIAGENT-988: 学園の判別でセッションを出さないときの応答。URL は DB の slug から作り、メールは載せない。
func TestTenantBindingResponse(t *testing.T) {
	t.Setenv("APP_URL", "https://shukatsu-ai.jp")
	tests := []struct {
		name       string
		err        *tenantbinding.RedirectError
		wantStatus int
		wantBody   map[string]string
	}{
		{
			name: "学園のサブドメインへ移す", err: &tenantbinding.RedirectError{Slug: "a"}, wantStatus: http.StatusConflict,
			wantBody: map[string]string{"error": "tenant_redirect", "code": "TENANT_REDIRECT", "redirect_url": "https://a.shukatsu-ai.jp/login?reason=tenant_redirect"},
		},
		{
			name: "別の学園で拒否し、利用者の学園を案内", err: &tenantbinding.RedirectError{Slug: "a", Mismatch: true, Reason: tenantbinding.ReasonOtherSchool}, wantStatus: http.StatusForbidden,
			wantBody: map[string]string{"error": "tenant mismatch", "code": "FORBIDDEN", "reason": "other_school", "redirect_url": "https://a.shukatsu-ai.jp/login"},
		},
		{
			name: "学園のドメインのメールが未確認", err: &tenantbinding.RedirectError{Mismatch: true, Reason: tenantbinding.ReasonEmailUnverified}, wantStatus: http.StatusForbidden,
			wantBody: map[string]string{"error": "tenant email not verified", "code": "FORBIDDEN", "reason": "email_unverified"},
		},
		{
			name: "ドメイン外の新規登録（J6）", err: &tenantbinding.RedirectError{Mismatch: true, Reason: tenantbinding.ReasonOutsideDomain}, wantStatus: http.StatusForbidden,
			wantBody: map[string]string{"error": "tenant mismatch", "code": "FORBIDDEN", "reason": "outside_domain"},
		},
		{
			name: "この学園の利用者でない（案内先なし）", err: &tenantbinding.RedirectError{Mismatch: true, Reason: tenantbinding.ReasonNotMember}, wantStatus: http.StatusForbidden,
			wantBody: map[string]string{"error": "tenant mismatch", "code": "FORBIDDEN", "reason": "not_member"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			ctx := echo.New().NewContext(httptest.NewRequest(http.MethodPost, "/api/auth/login", nil), rec)
			if err := tenantBindingResponse(ctx, tt.err); err != nil {
				t.Fatal(err)
			}
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			var got map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tt.wantBody) {
				t.Fatalf("body = %v, want %v", got, tt.wantBody)
			}
			for k, v := range tt.wantBody {
				if got[k] != v {
					t.Fatalf("body[%s] = %q, want %q", k, got[k], v)
				}
			}
		})
	}
}

func TestOAuthFailureURL(t *testing.T) {
	t.Setenv("APP_URL", "https://shukatsu-ai.jp")
	const base = "https://b.shukatsu-ai.jp"
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"学園のサブドメインへ移す（コードは出さない）", &tenantbinding.RedirectError{Slug: "a"}, "https://a.shukatsu-ai.jp/login?reason=tenant_redirect"},
		{"別の学園で拒否し、利用者の学園へ案内", &tenantbinding.RedirectError{Slug: "a", Mismatch: true, Reason: tenantbinding.ReasonOtherSchool}, "https://a.shukatsu-ai.jp/login?reason=tenant_mismatch"},
		{"案内先が無い別の学園の拒否は今のホストのログイン画面", &tenantbinding.RedirectError{Mismatch: true, Reason: tenantbinding.ReasonOtherSchool}, base + "/login?reason=tenant_mismatch"},
		{"学園のドメインのメールが未確認なら、今のホストで理由を出す", &tenantbinding.RedirectError{Mismatch: true, Reason: tenantbinding.ReasonEmailUnverified}, base + "/login?reason=email_unverified"},
		{"ドメイン外の新規登録（J6）なら、今のホストで理由を出す", &tenantbinding.RedirectError{Mismatch: true, Reason: tenantbinding.ReasonOutsideDomain}, base + "/login?reason=outside_domain"},
		{"この学園の利用者でなければ、今のホストで理由を出す", &tenantbinding.RedirectError{Mismatch: true, Reason: tenantbinding.ReasonNotMember}, base + "/login?reason=not_member"},
		{"それ以外の失敗は今まで通り", errors.New("boom"), base + "?error=auth_failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := oauthFailureURL(base, tt.err); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

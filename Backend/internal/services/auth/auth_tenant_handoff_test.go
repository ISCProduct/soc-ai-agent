package auth

import (
	"errors"
	"testing"
	"time"

	"Backend/internal/models"
	"Backend/internal/services/tenantbinding"
	"Backend/internal/services/tenantbinding/bindingtest"
)

// SOCAIAGENT-988: ルートのパスワードのログインを学園のサブドメインへ受け渡す。
// 照合値（handoff_bind）があるときだけ、残りのチェックを通常どおり通したうえで認証情報を返す。
func TestAuthServiceLogin_TenantHandoff(t *testing.T) {
	t.Setenv("APP_URL", "https://shukatsu-ai.jp")
	t.Setenv("USER_SECRET", "test-user-secret-0123456789abcdef")
	const bind = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ"
	longAgo := time.Now().Add(-11 * 24 * time.Hour)
	tests := []struct {
		name      string
		orgID     uint
		verified  bool
		lastLogin *time.Time
		host      uint
		bind      string
		wantErr   string
		wantResp  bool
	}{
		{name: "照合値あり・学園A の学生・ルート → 認証情報を返して学園へ", orgID: bindingtest.OrgA, verified: true, bind: bind,
			wantErr: "tenant_redirect", wantResp: true},
		{name: "照合値あり・既定組織・A のドメイン・ルート → A へ移して受け渡す", orgID: models.DefaultOrganizationID, verified: true, bind: bind,
			wantErr: "tenant_redirect", wantResp: true},
		{name: "照合値なし → 従来どおり認証情報を返さない", orgID: bindingtest.OrgA, verified: true,
			wantErr: "tenant_redirect"},
		{name: "照合値あり・メール未確認 → 未確認のエラーを優先", orgID: bindingtest.OrgA, bind: bind,
			wantErr: "email_not_verified"},
		{name: "照合値あり・10日以上ログインなし → 再認証のエラーを優先", orgID: bindingtest.OrgA, verified: true, lastLogin: &longAgo, bind: bind,
			wantErr: "re_verification_required"},
		{name: "照合値あり・学園B のサブドメイン（拒否）→ 認証情報を返さない", orgID: bindingtest.OrgA, verified: true, host: bindingtest.OrgB, bind: bind,
			wantErr: "tenant mismatch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			binder, _ := bindingtest.New()
			user := bindingTestUser(t, "s@a.example.ac.jp", tt.orgID, tt.verified)
			user.LastLoginAt = tt.lastLogin
			if tt.lastLogin != nil && user.EmailVerifiedAt != nil {
				// メールの確認は最終ログインより前（確認が後なのは再確認を済ませた直後だけ。SOCAIAGENT-1046）
				verified := tt.lastLogin.Add(-time.Hour)
				user.EmailVerifiedAt = &verified
			}
			svc := NewAuthService(&userRepoAuthStub{user: user}, &pendingRepoAuthStub{}, nil)
			svc.SetTenantBinder(binder)

			resp, err := svc.Login(LoginRequest{Email: user.Email, Password: "password123", HandoffBind: tt.bind}, tt.host)
			if err == nil || err.Error() != tt.wantErr {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if !tt.wantResp {
				if resp != nil {
					t.Fatal("認証情報を返してはいけない")
				}
				return
			}
			var re *tenantbinding.RedirectError
			if !errors.As(err, &re) || re.Slug != "a" {
				t.Fatalf("err = %#v, want 学園 a への案内", err)
			}
			if resp == nil || resp.UserID != user.ID || resp.UserToken == "" {
				t.Fatalf("resp = %+v, want 受け渡す認証情報", resp)
			}
			if user.LastLoginAt == nil || time.Since(*user.LastLoginAt) > time.Minute {
				t.Fatal("最終ログインを更新していない")
			}
		})
	}
}

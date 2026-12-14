package config

import (
	"net/url"
	"testing"
)

// Microsoft でのログインは3つの環境変数がそろい、テナントが common / consumers でないときだけ有効（SOCAIAGENT-985）。
func TestLoadMicrosoftConfig(t *testing.T) {
	tests := []struct {
		name                     string
		clientID, secret, tenant string
		wantEnabled              bool
	}{
		{"3つそろえば有効", "test-client-id", "test-secret", "organizations", true},
		{"何も無ければ無効", "", "", "", false},
		{"クライアント ID が無い", "", "test-secret", "organizations", false},
		{"シークレットが無い", "test-client-id", "", "organizations", false},
		{"テナントが無い", "test-client-id", "test-secret", "", false},
		{"common は無効（個人のアカウントを含む）", "test-client-id", "test-secret", "common", false},
		{"consumers は無効", "test-client-id", "test-secret", "Consumers", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MICROSOFT_CLIENT_ID", tt.clientID)
			t.Setenv("MICROSOFT_CLIENT_SECRET", tt.secret)
			t.Setenv("MICROSOFT_TENANT", tt.tenant)
			t.Setenv("BASE_URL", "https://api.test")
			cfg := LoadOAuthConfig()
			if got := cfg.Microsoft != nil; got != tt.wantEnabled {
				t.Fatalf("enabled = %v, want %v", got, tt.wantEnabled)
			}
			if !tt.wantEnabled {
				if cfg.MicrosoftAdminConsentURL("a4c016dc-3344-4772-a9f5-36f70ba1bfc0") != "" {
					t.Fatal("無効なのに同意の URL を出した")
				}
				return
			}
			m := cfg.Microsoft
			if m.Endpoint.AuthURL != "https://login.microsoftonline.com/organizations/oauth2/v2.0/authorize" ||
				m.Endpoint.TokenURL != "https://login.microsoftonline.com/organizations/oauth2/v2.0/token" ||
				m.RedirectURL != "https://api.test/api/auth/microsoft/callback" || cfg.MicrosoftTenant != "organizations" {
				t.Fatalf("設定が違う: %+v tenant=%q", m, cfg.MicrosoftTenant)
			}
			u, err := url.Parse(cfg.MicrosoftAdminConsentURL("a4c016dc-3344-4772-a9f5-36f70ba1bfc0"))
			if err != nil {
				t.Fatal(err)
			}
			if u.Host != "login.microsoftonline.com" || u.Path != "/a4c016dc-3344-4772-a9f5-36f70ba1bfc0/adminconsent" ||
				u.Query().Get("client_id") != "test-client-id" || u.Query().Get("redirect_uri") != "https://api.test/api/auth/microsoft/callback" {
				t.Fatalf("同意の URL が違う: %s", u)
			}
			if u.Query().Has("client_secret") {
				t.Fatal("シークレットを URL に載せた")
			}
		})
	}
}

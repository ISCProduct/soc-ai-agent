package config

import (
	"log/slog"
	"net/url"
	"os"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/github"
	"golang.org/x/oauth2/google"
)

type OAuthConfig struct {
	Google         *oauth2.Config
	GoogleCalendar *oauth2.Config
	GitHub         *oauth2.Config
	// Microsoft は学校の Microsoft（Entra ID）でのログイン（SOCAIAGENT-985）。設定が無い環境では nil（無効）。
	Microsoft *oauth2.Config
	// MicrosoftTenant は Entra の認可・discovery の URL に入れるテナント（標準は organizations）。
	MicrosoftTenant string
}

// MicrosoftAuthority は Entra のログインのホスト。
const MicrosoftAuthority = "https://login.microsoftonline.com"

// loadMicrosoftConfig は MICROSOFT_CLIENT_ID・MICROSOFT_CLIENT_SECRET・MICROSOFT_TENANT から設定を作る。
// どれかが空、または MICROSOFT_TENANT が common / consumers（個人の Microsoft アカウントを含む）なら nil（無効）。
// 値はログに出さない。
func loadMicrosoftConfig(baseURL string) (*oauth2.Config, string) {
	clientID := strings.TrimSpace(os.Getenv("MICROSOFT_CLIENT_ID"))
	secret := strings.TrimSpace(os.Getenv("MICROSOFT_CLIENT_SECRET"))
	tenant := strings.TrimSpace(os.Getenv("MICROSOFT_TENANT"))
	if clientID == "" && secret == "" && tenant == "" {
		return nil, ""
	}
	if clientID == "" || secret == "" || tenant == "" {
		slog.Warn("MICROSOFT_CLIENT_ID・MICROSOFT_CLIENT_SECRET・MICROSOFT_TENANT のどれかが空のため、Microsoft でのログインを無効にします")
		return nil, ""
	}
	switch strings.ToLower(tenant) {
	case "common", "consumers":
		slog.Warn("MICROSOFT_TENANT が common / consumers のため、Microsoft でのログインを無効にします（organizations にしてください）")
		return nil, ""
	}
	base := MicrosoftAuthority + "/" + url.PathEscape(tenant) + "/oauth2/v2.0"
	return &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: secret,
		RedirectURL:  baseURL + "/api/auth/microsoft/callback",
		Scopes:       []string{"openid", "profile", "email"},
		Endpoint: oauth2.Endpoint{
			AuthURL:   base + "/authorize",
			TokenURL:  base + "/token",
			AuthStyle: oauth2.AuthStyleInParams,
		},
	}, tenant
}

// MicrosoftAdminConsentURL は学校の管理者が「組織全体に代わって同意」する URL を返す（SOCAIAGENT-985）。
// 学校の Entra がユーザーの同意を許していないときに、学校の管理者へ渡す。Microsoft の設定が無ければ空。
// 同意の応答（tenant など）は認可に使わない。
func (c *OAuthConfig) MicrosoftAdminConsentURL(tenantID string) string {
	if c == nil || c.Microsoft == nil || tenantID == "" {
		return ""
	}
	q := url.Values{"client_id": {c.Microsoft.ClientID}, "redirect_uri": {c.Microsoft.RedirectURL}}
	return MicrosoftAuthority + "/" + url.PathEscape(tenantID) + "/adminconsent?" + q.Encode()
}

func LoadOAuthConfig() *OAuthConfig {
	baseURL := OAuthBaseURL()
	microsoft, microsoftTenant := loadMicrosoftConfig(baseURL)

	return &OAuthConfig{
		Microsoft:       microsoft,
		MicrosoftTenant: microsoftTenant,
		Google: &oauth2.Config{
			ClientID:     os.Getenv("GOOGLE_CLIENT_ID"),
			ClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"),
			RedirectURL:  baseURL + "/api/auth/google/callback",
			Scopes: []string{
				"https://www.googleapis.com/auth/userinfo.email",
				"https://www.googleapis.com/auth/userinfo.profile",
			},
			Endpoint: google.Endpoint,
		},
		// カレンダー連携用（既存ログインとは別フロー）
		GoogleCalendar: &oauth2.Config{
			ClientID:     os.Getenv("GOOGLE_CLIENT_ID"),
			ClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"),
			RedirectURL:  baseURL + "/api/google-calendar/callback",
			Scopes: []string{
				"https://www.googleapis.com/auth/calendar.events",
			},
			Endpoint: google.Endpoint,
		},
		GitHub: &oauth2.Config{
			ClientID:     os.Getenv("GITHUB_CLIENT_ID"),
			ClientSecret: os.Getenv("GITHUB_CLIENT_SECRET"),
			RedirectURL:  baseURL + "/api/auth/github/callback",
			Scopes: []string{
				"user:email",
				"read:user",
				"repo",     // プライベートリポジトリ・組織リポジトリへのアクセスに必要
				"read:org", // 所属組織のメンバーシップ情報取得に必要
			},
			Endpoint: github.Endpoint,
		},
	}
}

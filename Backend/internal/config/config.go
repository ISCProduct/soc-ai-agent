package config

import (
	"fmt"
	"log"
	"os"

	"github.com/joho/godotenv"
)

type Config struct {
	DBUser            string
	DBPass            string
	DBHost            string
	DBPort            string
	DBName            string
	ServerPort        string
	GBizInfoBaseURL   string
	GBizInfoToken     string
	EDINETBaseURL     string
	EDINETAPIKey      string
	AdminSecret       string
	ServiceSecret     string
	UserSecret        string
	CompanyUserSecret string
	OAuthStateSecret  string
}

// serviceSecretPlaceholder は .env.example / docs の例に入っている値。
// 公開されているため、これが設定されている状態は未設定と同じ扱いにする(#1158)。
const serviceSecretPlaceholder = "change-me-service-secret"

func LoadConfig() (*Config, error) {
	env := os.Getenv("APP_ENV")

	if env != "production" {
		// ローカル開発環境では .env ファイルを読み込む
		err := godotenv.Load()
		if err != nil {
			log.Println("Warning: .env file not found. Skipping.")
		}
	}

	adminSecret := os.Getenv("ADMIN_SECRET")
	serviceSecret := os.Getenv("SERVICE_SECRET")
	userSecret := os.Getenv("USER_SECRET")
	companyUserSecret := os.Getenv("COMPANY_USER_SECRET")
	oauthStateSecret := os.Getenv("OAUTH_STATE_SECRET")

	if env == "production" {
		if err := ValidateProductionForbiddenSecrets(env, adminSecret, serviceSecret, userSecret, companyUserSecret, oauthStateSecret); err != nil {
			log.Fatal(err)
		}
		// 本番環境: シークレット未設定・プレースホルダーのまま起動禁止
		placeholders := map[string]string{
			"ADMIN_SECRET":        "change-me-admin-secret",
			"USER_SECRET":         "change-me-user-secret",
			"COMPANY_USER_SECRET": "change-me-company-user-secret",
			"OAUTH_STATE_SECRET":  "change-me-oauth-state-secret",
		}
		vals := map[string]string{
			"ADMIN_SECRET":        adminSecret,
			"USER_SECRET":         userSecret,
			"COMPANY_USER_SECRET": companyUserSecret,
			"OAUTH_STATE_SECRET":  oauthStateSecret,
		}
		for key, val := range vals {
			if val == "" || val == placeholders[key] {
				log.Fatalf("%s が未設定またはプレースホルダーのままです。本番環境では必ず安全な値を設定してください。", key)
			}
		}
	} else {
		if adminSecret == "" {
			log.Println("WARNING: ADMIN_SECRET が設定されていません。管理者認証トークンの検証が無効化されます。本番環境では必ず設定してください。")
		}
		if userSecret == "" {
			log.Println("WARNING: USER_SECRET が設定されていません。ユーザー認証が利用できません。本番環境では必ず設定してください。")
		}
		if companyUserSecret == "" {
			log.Println("WARNING: COMPANY_USER_SECRET が設定されていません。企業ポータル認証が利用できません。本番環境では必ず設定してください。")
		}
		if oauthStateSecret == "" {
			log.Fatal("OAUTH_STATE_SECRET が設定されていません。OAuth CSRF 対策が機能しないため起動を中止します。.env に OAUTH_STATE_SECRET を設定してください。")
		}
	}

	// SERVICE_SECRET は「CIが既知の値で叩くための静的共有シークレット」で、
	// ADMIN_SECRET(管理者/職員トークンのHMAC鍵)とは別の値でなければ分離した意味が無い(#1158)。
	// 次のどちらかなら未設定として扱い、EchoStaticSecretAuth に503で fail-close させる。
	//   - .env.example のプレースホルダーのまま: 公開されている値なので、そのまま本番へ出ると
	//     /api/admin/whats-new/ingest と /api/admin/training/stats を誰でも叩ける
	//   - ADMIN_SECRET と同値: 兼用へ戻っており、HMAC鍵の露出面がCIまで広がる
	// 本番の必須チェック(log.Fatalf)には入れない。Terraform apply より先に新しいイメージが
	// デプロイされた時点で本番が起動不能になる方が影響が大きい(COMPANY_USER_SECRET の
	// 追加漏れで実際に起きた)。未設定でも落ちるのはサービス間呼び出しだけで、取りこぼしは
	// 次回の取り込みで回収される。ADMIN_SECRET へのフォールバックはしない。
	if serviceSecret == serviceSecretPlaceholder {
		log.Println("WARNING: SERVICE_SECRET が .env.example のプレースホルダーのままです。未設定として扱います。")
		serviceSecret = ""
	}
	if serviceSecret != "" && serviceSecret == adminSecret {
		log.Println("WARNING: SERVICE_SECRET が ADMIN_SECRET と同値です。CIが知る共有シークレットと管理者トークンのHMAC鍵は別値にしてください。未設定として扱います。")
		serviceSecret = ""
	}
	if serviceSecret == "" {
		log.Println("WARNING: SERVICE_SECRET が未設定です。CI・運用からのサービス間呼び出し(X-Admin-Secret)は503で拒否されます。")
	}

	cfg := &Config{
		DBUser:          os.Getenv("DB_USER"),
		DBPass:          os.Getenv("DB_PASSWORD"),
		DBHost:          os.Getenv("DB_HOST"),
		DBPort:          os.Getenv("DB_PORT"),
		DBName:          os.Getenv("DB_NAME"),
		ServerPort:      get("SERVER_PORT", "8080"),
		GBizInfoBaseURL: get("GBIZINFO_BASE_URL", ""),
		GBizInfoToken:   getFirst("GBIZINFO_API_KEY", "GBIZINFO_API_TOKEN"),
		// EDINET API（有価証券報告書の取得）。キーが空なら EDINET の取り込みは行わない（SOCAIAGENT-726）。
		EDINETBaseURL:     get("EDINET_BASE_URL", "https://api.edinet-fsa.go.jp/api/v2"),
		EDINETAPIKey:      os.Getenv("EDINET_API_KEY"),
		AdminSecret:       adminSecret,
		ServiceSecret:     serviceSecret,
		UserSecret:        userSecret,
		CompanyUserSecret: companyUserSecret,
		OAuthStateSecret:  oauthStateSecret,
	}

	// 必須値チェック
	if cfg.DBHost == "" || cfg.DBPort == "" || cfg.DBUser == "" || cfg.DBPass == "" || cfg.DBName == "" {
		log.Fatal("Missing one or more required environment variables for database connection")
	}

	return cfg, nil
}

// DSN は mysql ドライバ用の接続文字列を返す（例: user:pass@tcp(host:port)/dbname?parseTime=true&charset=utf8mb4&loc=Local）
func (c *Config) DSN() string {
	return fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?parseTime=true&charset=utf8mb4&loc=Local",
		c.DBUser, c.DBPass, c.DBHost, c.DBPort, c.DBName)
}

func get(key, def string) string {
	value := os.Getenv(key)
	if value == "" {
		return def
	}
	return value
}

// getFirst returns the first non-empty value among the given env var names.
func getFirst(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

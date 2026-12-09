package config

import (
	"strings"
	"testing"
)

func TestValidateProductionForbiddenSecrets(t *testing.T) {
	valid := map[string]string{
		"ADMIN_SECRET":        "prod-admin-secret-value",
		"SERVICE_SECRET":      "prod-service-secret",
		"USER_SECRET":         "prod-user-secret",
		"COMPANY_USER_SECRET": "prod-company-user-secret",
		"OAUTH_STATE_SECRET":  "prod-oauth-state-secret",
	}
	e2e := map[string]string{
		"ADMIN_SECRET":        "e2e-test-admin-secret",
		"SERVICE_SECRET":      "e2e-test-service-secret",
		"USER_SECRET":         "e2e-test-user-secret",
		"COMPANY_USER_SECRET": "e2e-test-company-user-secret",
		"OAUTH_STATE_SECRET":  "e2e-test-oauth-state-secret",
	}

	t.Run("非本番なら e2e 固定値でも通す", func(t *testing.T) {
		err := ValidateProductionForbiddenSecrets(
			"development",
			e2e["ADMIN_SECRET"], e2e["SERVICE_SECRET"], e2e["USER_SECRET"],
			e2e["COMPANY_USER_SECRET"], e2e["OAUTH_STATE_SECRET"],
		)
		if err != nil {
			t.Fatalf("開発では拒否しない: %v", err)
		}
	})

	for key := range e2e {
		t.Run("本番で "+key+" が e2e-test なら拒否", func(t *testing.T) {
			secrets := copySecretMap(valid)
			secrets[key] = e2e[key]
			err := ValidateProductionForbiddenSecrets(
				"production",
				secrets["ADMIN_SECRET"], secrets["SERVICE_SECRET"], secrets["USER_SECRET"],
				secrets["COMPANY_USER_SECRET"], secrets["OAUTH_STATE_SECRET"],
			)
			if err == nil {
				t.Fatal("本番では e2e 固定値を拒否するはず")
			}
			if !strings.Contains(err.Error(), key) {
				t.Fatalf("エラーに変数名を含める: %v", err)
			}
		})
	}

	t.Run("本番で安全な値なら通す", func(t *testing.T) {
		err := ValidateProductionForbiddenSecrets(
			"production",
			valid["ADMIN_SECRET"], valid["SERVICE_SECRET"], valid["USER_SECRET"],
			valid["COMPANY_USER_SECRET"], valid["OAUTH_STATE_SECRET"],
		)
		if err != nil {
			t.Fatalf("本番の正当な値は通す: %v", err)
		}
	})
}

func copySecretMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

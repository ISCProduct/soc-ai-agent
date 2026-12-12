package config

import (
	"fmt"
	"strings"
)

const productionE2EPrefix = "e2e-test-"

// ValidateProductionForbiddenSecrets は本番で追跡済み e2e 固定シークレットの誤設定を拒否する（SOCAIAGENT-903）。
func ValidateProductionForbiddenSecrets(
	env, adminSecret, serviceSecret, userSecret, companyUserSecret, oauthStateSecret string,
) error {
	if env != "production" {
		return nil
	}
	checks := map[string]string{
		"ADMIN_SECRET":        adminSecret,
		"SERVICE_SECRET":      serviceSecret,
		"USER_SECRET":         userSecret,
		"COMPANY_USER_SECRET": companyUserSecret,
		"OAUTH_STATE_SECRET":  oauthStateSecret,
	}
	for key, val := range checks {
		if strings.HasPrefix(val, productionE2EPrefix) {
			return fmt.Errorf("%s に公開 e2e 用の固定値が設定されています。本番では使用できません。", key)
		}
	}
	return nil
}

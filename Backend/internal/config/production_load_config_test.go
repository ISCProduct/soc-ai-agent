package config_test

import (
	"os"
	"os/exec"
	"testing"

	"Backend/internal/config"
)

func configLoadInSubprocess(t *testing.T) {
	t.Helper()
	_, _ = config.LoadConfig()
	os.Exit(2)
}

const productionLoadConfigSubprocessEnv = "SOCAIAGENT903_LOAD_CONFIG_SUBPROCESS"

// LoadConfig が本番 e2e 固定シークレットで起動拒否すること（SOCAIAGENT-903）。
func TestLoadConfig_本番でe2e固定ADMIN_SECRETは拒否(t *testing.T) {
	if os.Getenv(productionLoadConfigSubprocessEnv) == "1" {
		setDBEnv(t)
		t.Setenv("APP_ENV", "production")
		t.Setenv("ADMIN_SECRET", "e2e-test-admin-secret")
		t.Setenv("USER_SECRET", "prod-user-secret")
		t.Setenv("COMPANY_USER_SECRET", "prod-company-user-secret")
		t.Setenv("OAUTH_STATE_SECRET", "prod-oauth-state-secret")
		t.Setenv("SERVICE_SECRET", "prod-service-secret")

		configLoadInSubprocess(t)
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestLoadConfig_本番でe2e固定ADMIN_SECRETは拒否$", "-test.count=1")
	cmd.Env = append(os.Environ(), productionLoadConfigSubprocessEnv+"=1")
	err := cmd.Run()
	exitErr, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("サブプロセス起動に失敗: %v", err)
	}
	if exitErr.ExitCode() == 0 {
		t.Fatal("LoadConfig は本番 e2e 固定値で終了コード非0のはず")
	}
}

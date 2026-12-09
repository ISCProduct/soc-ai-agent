package config_test

import (
	"os"
	"os/exec"
	"strings"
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
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("LoadConfig は本番 e2e 固定値で起動を拒否するはず\n%s", out)
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("サブプロセス起動に失敗: %v\n%s", err, out)
	}
	// 拒否は log.Fatal(終了コード1)。検証を外すと子は os.Exit(2) で終わるので、ここで区別できる。
	if exitErr.ExitCode() != 1 {
		t.Fatalf("終了コード 1 を期待: got %d\n%s", exitErr.ExitCode(), out)
	}
	if !strings.Contains(string(out), "ADMIN_SECRET に公開 e2e 用の固定値") {
		t.Fatalf("拒否の診断文が出力に無い:\n%s", out)
	}
}

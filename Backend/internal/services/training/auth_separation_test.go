package training_test

// 学習データAPIの認証の切り分けを、ソース上で固定する。
//
// stats は件数だけを返すのでサービス間認証(X-Admin-Secret)で足りるが、
// export は候補者の発話と選考結果を返すため管理者本人の認証が要る。
// 片方を緩めたときに、もう片方まで一緒に緩むのを防ぐ。

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestTrainingAPI_認証の切り分け(t *testing.T) {
	src, err := os.ReadFile("../../../cmd/server/main.go")
	if err != nil {
		t.Skipf("main.go を読めない: %v", err)
	}
	text := string(src)

	statsLine := findLine(text, "/admin/training/stats")
	exportLine := findLine(text, "/training/export")
	adminEntryLine := findAdminEntryGroupLine(text)

	if statsLine == "" {
		t.Fatal("stats のルート登録が見つからない")
	}
	if exportLine == "" {
		t.Fatal("export のルート登録が見つからない")
	}
	if adminEntryLine == "" {
		t.Fatal("adminEntry グループ定義が見つからない")
	}

	// stats: 件数のみ。サービス間認証で叩ける。
	if !strings.Contains(statsLine, "EchoStaticSecretAuth") {
		t.Errorf("stats はサービス間認証であるべき: %s", strings.TrimSpace(statsLine))
	}

	// export: 個人情報を含む。管理者本人の認証(adminEntry グループ)から外さない。
	if !strings.Contains(exportLine, "adminEntry") {
		t.Errorf("export は管理者認証の配下に置くこと: %s", strings.TrimSpace(exportLine))
	}
	if strings.Contains(exportLine, "EchoStaticSecretAuth") {
		t.Errorf("export を共有シークレット認証にしてはいけない: %s", strings.TrimSpace(exportLine))
	}

	// SOCAIAGENT-752: 担当校付き is_admin も弾く。EchoRequireAdmin だけでは足りない。
	if !strings.Contains(adminEntryLine, "EchoRequirePlatformAdmin") {
		t.Errorf("adminEntry はシステム管理者専用(EchoRequirePlatformAdmin)であること: %s", strings.TrimSpace(adminEntryLine))
	}
	if strings.Contains(adminEntryLine, "EchoRequireAdmin()") {
		t.Errorf("adminEntry を EchoRequireAdmin に戻してはいけない（担当校付き管理者を通してしまう）: %s", strings.TrimSpace(adminEntryLine))
	}
}

// TestAdminEntry_企業ユーザー招待もシステム管理者専用 は company-users が
// adminEntry（= EchoRequirePlatformAdmin）配下に残っていることを固定する（SOCAIAGENT-752）。
func TestAdminEntry_企業ユーザー招待もシステム管理者専用(t *testing.T) {
	src, err := os.ReadFile("../../../cmd/server/main.go")
	if err != nil {
		t.Skipf("main.go を読めない: %v", err)
	}
	text := string(src)

	adminEntryLine := findAdminEntryGroupLine(text)
	if adminEntryLine == "" || !strings.Contains(adminEntryLine, "EchoRequirePlatformAdmin") {
		t.Fatalf("adminEntry が EchoRequirePlatformAdmin でない: %s", strings.TrimSpace(adminEntryLine))
	}

	for _, path := range []string{
		`"/companies/:id/company-users"`,
		`"/companies/:id/company-users/:userID"`,
	} {
		line := findLine(text, path)
		if line == "" {
			t.Fatalf("ルート登録が見つからない: %s", path)
		}
		if !strings.Contains(line, "adminEntry") {
			t.Errorf("企業ユーザーAPIは adminEntry 配下に置くこと: %s", strings.TrimSpace(line))
		}
	}
}

func TestAdminEntry_メール再送は従来の管理者認証を維持する(t *testing.T) {
	src, err := os.ReadFile("../../../cmd/server/main.go")
	if err != nil {
		t.Fatal(err)
	}
	line := findLine(string(src), "/company-entry-submissions/:id/resend-email")
	for _, required := range []string{`api.POST("/admin/company-entry-submissions/:id/resend-email"`, "EchoAdminAuth(", "EchoRequireAdmin()"} {
		if !strings.Contains(line, required) {
			t.Errorf("メール再送のルートに %s が必要: %s", required, strings.TrimSpace(line))
		}
	}
}

func findLine(text, needle string) string {
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, needle) && !strings.HasPrefix(strings.TrimSpace(line), "//") {
			if regexp.MustCompile(`\.(GET|POST|PATCH)\(`).MatchString(line) {
				return line
			}
		}
	}
	return ""
}

func findAdminEntryGroupLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		if strings.Contains(line, "adminEntry :=") && strings.Contains(line, `Group("/admin"`) {
			return line
		}
	}
	return ""
}

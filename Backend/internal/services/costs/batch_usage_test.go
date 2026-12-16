package costs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/internal/models"
	openaiPkg "Backend/internal/openai"
	"Backend/internal/repositories"
)

// 手で走らせるバッチの AI 使用量は、機能名付きで api_call_logs に記録する（SOCAIAGENT-964）。
// 記録は呼び出しの中で書き終える（裏で書くと、最後の呼び出しの直後にバッチが終わったときに落ちる）。
func TestAttachBatchUsage_機能名付きで呼び出しの中で記録する(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	var saved []models.APICallLog
	if err := db.Callback().Create().After("gorm:create").Register("test:capture", func(tx *gorm.DB) {
		if e, ok := tx.Statement.Dest.(*models.APICallLog); ok {
			saved = append(saved, *e)
		}
	}); err != nil {
		t.Fatal(err)
	}

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `api_call_logs`").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	// 月次の上限の確認（今月の合計）
	mock.ExpectQuery("FROM `?api_call_logs`?").WillReturnRows(sqlmock.NewRows([]string{"total"}).AddRow(0.0))

	ai := &openaiPkg.Client{}
	AttachBatchUsage(ai, repositories.NewAPICallLogRepository(db))
	if ai.OnUsage == nil {
		t.Fatal("使用量の記録が付いていない")
	}
	ai.OnUsage(openaiPkg.Usage{Model: "gpt-4o-mini", PromptTokens: 100, CompletionTokens: 20, Provider: "openai", Feature: "company_parse"})

	// 戻った時点で書き終わっていること（待たずに確かめる）
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("呼び出しの中で記録を書き終えていない: %v", err)
	}
	if len(saved) != 1 {
		t.Fatalf("記録の件数 = %d, want 1", len(saved))
	}
	if saved[0].Feature != "company_parse" || saved[0].Model != "gpt-4o-mini" {
		t.Errorf("記録 = feature %q model %q, want company_parse / gpt-4o-mini", saved[0].Feature, saved[0].Model)
	}
}

func TestAttachBatchUsage_nilでも落ちない(t *testing.T) {
	AttachBatchUsage(nil, nil)
}

// AI クライアントを作る cmd は、使用量の記録とガードを付けること（SOCAIAGENT-964 の再発防止）。
// 新しいバッチを足したときに付け忘れると、AI コスト画面・月次アラート・予算の集計から漏れる。
func TestAICommandsAttachUsage(t *testing.T) {
	// 付けなくてよい cmd と理由
	exempt := map[string]string{
		"server": "サーバーは OnUsage（裏で書く）とガードを自前で付けている（cmd/server/main.go）",
		"api":    "開発用にプロンプトを1回投げるだけの道具で、DB に接続しない",
		"cli":    "開発用のチャットの道具で、DB に接続しない",
	}
	files, err := filepath.Glob("../../../cmd/*/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("cmd のファイルが見つからない: %v", err)
	}
	creates := map[string]bool{}
	attaches := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Base(filepath.Dir(f))
		if strings.Contains(string(b), "openai.NewFromEnv(") {
			creates[dir] = true
		}
		if strings.Contains(string(b), "costs.AttachBatchUsage(") {
			attaches[dir] = true
		}
	}
	for _, dir := range []string{"crawl", "regenerate-profiles", "fill-name-readings"} {
		if !creates[dir] {
			t.Errorf("cmd/%s が AI クライアントを作っていない（検査が空振りしている）", dir)
		}
	}
	for dir := range creates {
		if _, ok := exempt[dir]; ok {
			continue
		}
		if !attaches[dir] {
			t.Errorf("cmd/%s は AI クライアントを作るのに、costs.AttachBatchUsage で使用量の記録とガードを付けていない", dir)
		}
	}
}

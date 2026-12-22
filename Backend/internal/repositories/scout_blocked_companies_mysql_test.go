package repositories

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"

	"Backend/domain/repository"
)

// SOCAIAGENT-1019: ブロック中の企業の一覧を実 MySQL で確かめる。TEST_MYSQL_DSN が無ければ Skip（CI は MySQL なし）。
// 他の学生のブロックが混ざらない・企業の行が無いブロックも名前を空で返す・論理削除した企業も名前を空で返す・
// ブロックした順、の4点。
func TestScoutRepository_ListBlockedCompanies_MySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "scout_blocked")
	// 企業の行が無いブロックを作るため、このテストでは外部キーを張らない（本番は ON DELETE CASCADE）
	for _, stmt := range []string{
		`CREATE TABLE companies (
			id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
			name VARCHAR(255) NOT NULL,
			email VARCHAR(255) NULL,
			deleted_at DATETIME(3) NULL
		)`,
		`CREATE TABLE scout_company_blocks (
			id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
			user_id BIGINT UNSIGNED NOT NULL,
			company_id BIGINT UNSIGNED NOT NULL,
			created_at DATETIME(3) NULL,
			UNIQUE KEY uk_scout_company_blocks (user_id, company_id)
		)`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("テーブル作成に失敗: %v", err)
		}
	}
	// 合成データ。企業 99 は行が無い（名前が取れない）。企業 4 は論理削除済み
	if err := db.Exec(`INSERT INTO companies (id, name, email, deleted_at) VALUES
		(1, 'サンプル商事', 'info-1@example.test', NULL),
		(2, 'サンプル株式会社', 'info-2@example.test', NULL),
		(3, '別の学生だけがブロックした企業', 'info-3@example.test', NULL),
		(4, '論理削除した企業', 'info-4@example.test', '2026-12-01 00:00:00')`).Error; err != nil {
		t.Fatal(err)
	}
	// 学生 101 は 2 → 99 → 1 → 4 の順にブロック。学生 202 は 3 をブロック
	if err := db.Exec(`INSERT INTO scout_company_blocks (id, user_id, company_id) VALUES
		(1, 101, 2), (2, 202, 3), (3, 101, 99), (4, 101, 1), (5, 101, 4)`).Error; err != nil {
		t.Fatal(err)
	}

	repo := NewScoutRepository(db)
	got, err := repo.ListBlockedCompanies(context.Background(), 101)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	want := []repository.BlockedCompany{
		{ID: 2, Name: "サンプル株式会社"},
		{ID: 99, Name: ""},
		{ID: 1, Name: "サンプル商事"},
		{ID: 4, Name: ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}

	none, err := repo.ListBlockedCompanies(context.Background(), 303)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if none == nil || len(none) != 0 {
		t.Fatalf("ブロックの無い学生は空のスライス: %#v", none)
	}
}

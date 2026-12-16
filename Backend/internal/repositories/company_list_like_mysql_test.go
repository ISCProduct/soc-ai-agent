package repositories

import (
	"context"
	"os"
	"sort"
	"strings"
	"testing"

	"Backend/internal/models"

	"gorm.io/gorm"
)

// 公開の企業一覧（GetCompaniesFiltered・GetCorrelationCompaniesFiltered）の部分一致で、
// 検索語のワイルドカードを文字どおりに扱うことを実際の MySQL で確かめる（SOCAIAGENT-962）。
// sqlmock は SQL を解釈しないため、ESCAPE の書き方の誤りはこのテストでしか見つからない。
func TestCompanyListLikeMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	t.Setenv("COMPANY_REGISTRY_GATE", "false")
	db := newIsolatedMySQLTestDB(t, dsn, "company_list_like_test")
	createCompanyListLikeTables(t, db)
	repo := NewCompanyQueryRepository(db)

	byName := []struct {
		name string
		q    string
		want []string
	}{
		{"部分一致", "日立", []string{"日立システムズ"}},
		{"パーセントは文字どおり", "%", []string{"100%カンパニー"}},
		{"アンダースコアは文字どおり", "A_B", []string{"A_B商事"}},
		{"エスケープ文字を含む社名", "Yahoo!", []string{"Yahoo!ジャパン"}},
		{"バックスラッシュを含む入力でもエラーにしない", `\`, []string{`円\マーク`}},
	}
	for _, tt := range byName {
		t.Run("GetCompaniesFiltered/企業名/"+tt.name, func(t *testing.T) {
			got, total, err := repo.GetCompaniesFiltered(20, 0, "", tt.q, "")
			if err != nil {
				t.Fatalf("GetCompaniesFiltered(name=%q) error = %v", tt.q, err)
			}
			assertCompanyNames(t, got, total, tt.want)
		})
		t.Run("GetCorrelationCompaniesFiltered/"+tt.name, func(t *testing.T) {
			got, total, err := repo.GetCorrelationCompaniesFiltered(context.Background(), 20, 0, tt.q)
			if err != nil {
				t.Fatalf("GetCorrelationCompaniesFiltered(name=%q) error = %v", tt.q, err)
			}
			assertCompanyNames(t, got, total, tt.want)
		})
	}

	byTech := []struct {
		name string
		q    string
		want []string
	}{
		{"技術の部分一致（tech_stack）", "Go", []string{"日立システムズ"}},
		{"infra_stack も見る", "AWS", []string{"100件カンパニー"}},
		{"cicd_tools も見る", "Jenkins", []string{"AXB商事"}},
		{"パーセントは文字どおり", "%", []string{"100%カンパニー"}},
		{"アンダースコアは文字どおり", "C_D", []string{"A_B商事"}},
	}
	for _, tt := range byTech {
		t.Run("GetCompaniesFiltered/技術/"+tt.name, func(t *testing.T) {
			got, total, err := repo.GetCompaniesFiltered(20, 0, "", "", tt.q)
			if err != nil {
				t.Fatalf("GetCompaniesFiltered(tech=%q) error = %v", tt.q, err)
			}
			assertCompanyNames(t, got, total, tt.want)
		})
	}
}

func assertCompanyNames(t *testing.T, got []models.Company, total int64, want []string) {
	t.Helper()
	names := make([]string, 0, len(got))
	for _, c := range got {
		names = append(names, c.Name)
	}
	sort.Strings(names)
	w := append([]string(nil), want...)
	sort.Strings(w)
	if strings.Join(names, ",") != strings.Join(w, ",") {
		t.Errorf("企業 = %v, want %v", names, w)
	}
	if total != int64(len(want)) {
		t.Errorf("total = %d, want %d", total, len(want))
	}
}

func createCompanyListLikeTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	// 一覧の絞り込み・相関図の除外条件・ゲスト投稿の表示ガードが参照する列だけを持つ最小のテーブル。
	stmts := []string{
		`CREATE TABLE companies (
			id bigint unsigned NOT NULL AUTO_INCREMENT,
			name varchar(255) NOT NULL,
			industry varchar(100) DEFAULT NULL,
			tech_stack text,
			infra_stack text,
			cicd_tools text,
			is_active tinyint(1) NOT NULL DEFAULT 1,
			data_status varchar(32) NOT NULL DEFAULT 'published',
			is_guest_entry tinyint(1) NOT NULL DEFAULT 0,
			registry_status varchar(32) DEFAULT NULL,
			registry_checked_at datetime(3) DEFAULT NULL,
			corporate_kind varchar(8) DEFAULT NULL,
			registry_closed_on date DEFAULT NULL,
			employee_count int DEFAULT NULL,
			created_at datetime(3) DEFAULT NULL,
			updated_at datetime(3) DEFAULT NULL,
			deleted_at datetime(3) DEFAULT NULL,
			PRIMARY KEY (id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE company_entry_submissions (
			id bigint unsigned NOT NULL AUTO_INCREMENT,
			company_id bigint unsigned NOT NULL,
			PRIMARY KEY (id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE company_market_info (
			id bigint unsigned NOT NULL AUTO_INCREMENT,
			company_id bigint unsigned NOT NULL,
			is_listed tinyint(1) NOT NULL DEFAULT 0,
			PRIMARY KEY (id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`INSERT INTO companies (name, tech_stack, infra_stack, cicd_tools, is_active) VALUES
			('日立システムズ', 'Go', '', '', 1),
			('100%カンパニー', '100%TypeScript', '', '', 1),
			('100件カンパニー', '', 'AWS', '', 1),
			('A_B商事', 'C_D', '', '', 1),
			('AXB商事', 'CXD', '', 'Jenkins', 1),
			('Yahoo!ジャパン', '', '', '', 1),
			('円\\マーク', '', '', '', 1),
			('停止中の日立', 'Go', '', '', 0)`,
	}
	for _, s := range stmts {
		if err := db.Exec(s).Error; err != nil {
			t.Fatalf("テスト用テーブルの準備に失敗: %v", err)
		}
	}
}

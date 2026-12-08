package repositories

import (
	"os"
	"strings"
	"testing"

	"Backend/internal/models"

	"gorm.io/gorm"
)

func TestEscapeCompanyNameLike(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"通常の文字はそのまま", "日立", "日立"},
		{"パーセントはワイルドカードにしない", "100%", "100!%"},
		{"アンダースコアはワイルドカードにしない", "a_b", "a!_b"},
		{"エスケープ文字自身も逃がす", "Yahoo!", "Yahoo!!"},
		{"バックスラッシュは普通の文字として扱う", `a\b`, `a\b`},
		{"組み合わせ", "!%_", "!!!%!_"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := escapeCompanyNameLike(tt.in); got != tt.want {
				t.Errorf("escapeCompanyNameLike(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// 企業名の部分一致検索を実際の MySQL で流す（SOCAIAGENT-849）。
// sqlmock は SQL を解釈しないため、ESCAPE の書き方の誤りはこのテストでしか見つからない。
func TestFindAllActiveNamesMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "company_name_like_test")
	createCompanyNameLikeTables(t, db)

	repos := []struct {
		name string
		find func(q string, limit int) ([]string, error)
	}{
		{"CompanyRepository", func(q string, limit int) ([]string, error) {
			names, err := NewCompanyRepository(db).FindAllActiveNames(q, limit)
			return companyNamesOf(names), err
		}},
		{"CompanyPublicRepository", func(q string, limit int) ([]string, error) {
			names, err := NewCompanyPublicRepository(db).FindAllActiveNames(q, limit)
			return companyNamesOf(names), err
		}},
	}
	tests := []struct {
		name string
		q    string
		want []string
	}{
		{"部分一致", "日立", []string{"日立システムズ"}},
		{"パーセントは文字どおり", "%", []string{"100%カンパニー"}},
		{"アンダースコアは文字どおり", "A_B", []string{"A_B商事"}},
		{"エスケープ文字を含む社名", "Yahoo!", []string{"Yahoo!ジャパン"}},
		{"バックスラッシュを含む入力でもエラーにしない", `\`, []string{`円\マーク`}},
		{"停止中の企業は返さない", "停止", []string{}},
	}
	for _, repo := range repos {
		for _, tt := range tests {
			t.Run(repo.name+"/"+tt.name, func(t *testing.T) {
				got, err := repo.find(tt.q, 20)
				if err != nil {
					t.Fatalf("FindAllActiveNames(%q) error = %v", tt.q, err)
				}
				if strings.Join(got, ",") != strings.Join(tt.want, ",") {
					t.Errorf("FindAllActiveNames(%q) = %v, want %v", tt.q, got, tt.want)
				}
			})
		}
	}
}

func companyNamesOf(rows []models.CompanyName) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Name)
	}
	return out
}

func createCompanyNameLikeTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	// 検索とゲスト投稿の表示ガードが参照する列だけを持つ最小のテーブル。
	stmts := []string{
		`CREATE TABLE companies (
			id bigint unsigned NOT NULL AUTO_INCREMENT,
			name varchar(255) NOT NULL,
			is_active tinyint(1) NOT NULL DEFAULT 1,
			data_status varchar(32) NOT NULL DEFAULT 'published',
			is_guest_entry tinyint(1) NOT NULL DEFAULT 0,
			deleted_at datetime(3) DEFAULT NULL,
			PRIMARY KEY (id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE company_entry_submissions (
			id bigint unsigned NOT NULL AUTO_INCREMENT,
			company_id bigint unsigned NOT NULL,
			PRIMARY KEY (id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`INSERT INTO companies (name, is_active) VALUES
			('日立システムズ', 1), ('100%カンパニー', 1), ('100件カンパニー', 1),
			('A_B商事', 1), ('AXB商事', 1), ('Yahoo!ジャパン', 1),
			('円\\マーク', 1), ('停止中の会社', 0)`,
	}
	for _, s := range stmts {
		if err := db.Exec(s).Error; err != nil {
			t.Fatalf("テスト用テーブルの準備に失敗: %v", err)
		}
	}
}

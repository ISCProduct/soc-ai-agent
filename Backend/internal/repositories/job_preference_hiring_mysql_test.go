package repositories

import (
	"os"
	"strings"
	"testing"
)

// 職種の加点に使う「その職種の募集がある企業」は、学生に見える求人だけで判定する（SOCAIAGENT-961）。
// 削除・非公開・下書きの求人しか無い企業は対象にしない。生の SQL なので実際の MySQL で確かめる。
func TestCompanyIDsHiringCategoryMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "hiring_category_test")
	stmts := []string{
		`CREATE TABLE job_categories (
			id bigint unsigned NOT NULL,
			parent_id bigint unsigned DEFAULT NULL,
			PRIMARY KEY (id)
		) ENGINE=InnoDB`,
		`CREATE TABLE company_job_positions (
			id bigint unsigned NOT NULL AUTO_INCREMENT,
			company_id bigint unsigned NOT NULL,
			job_category_id bigint unsigned NOT NULL DEFAULT 0,
			is_active tinyint(1) NOT NULL DEFAULT 1,
			data_status varchar(32) NOT NULL DEFAULT 'published',
			deleted_at datetime(3) DEFAULT NULL,
			PRIMARY KEY (id)
		) ENGINE=InnoDB`,
		// 10 が大分類、11 がその子
		`INSERT INTO job_categories (id, parent_id) VALUES (10, NULL), (11, 10), (20, NULL)`,
		`INSERT INTO company_job_positions (company_id, job_category_id, is_active, data_status, deleted_at) VALUES
			(1, 11, 1, 'published', NULL),
			(2, 11, 1, 'published', '2026-01-01 00:00:00'),
			(3, 11, 0, 'published', NULL),
			(4, 11, 1, 'draft', NULL),
			(5, 11, 0, 'draft', NULL), (5, 11, 1, 'published', NULL),
			(6, 20, 1, 'published', NULL)`,
	}
	for _, s := range stmts {
		if err := db.Exec(s).Error; err != nil {
			t.Fatalf("テスト用テーブルの準備に失敗: %v", err)
		}
	}
	repo := NewJobPreferenceRepository(db)
	ids := []uint{1, 2, 3, 4, 5, 6}

	for _, cat := range []uint{11, 10} { // 小分類で選んでも、大分類で選んでも同じ
		got, err := repo.CompanyIDsHiringCategory(ids, cat)
		if err != nil {
			t.Fatalf("CompanyIDsHiringCategory(%d) error = %v", cat, err)
		}
		want := map[uint]bool{1: true, 5: true}
		for _, id := range ids {
			if got[id] != want[id] {
				t.Errorf("職種 %d・企業 %d: 加点の対象=%v, want %v（2 削除・3 非公開・4 下書き・5 公開もある・6 別の職種）", cat, id, got[id], want[id])
			}
		}
	}
}

package repositories

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"Backend/internal/models"
)

// 関係一覧のガードを端点ごとの条件へ書き換えても、返す行と並び順が書き換え前と同じことを
// 実際の MySQL で確かめる（SOCAIAGENT-1028）。
// 書き換え前の SQL（c.id IN (端点4本)）をここに残し、同じデータで突き合わせる。
// 書き換えを誤ると、審査前のゲスト投稿や停止中の企業が未認証の API に出る。
const relationsGuardBeforeSQL = `
NOT EXISTS (
	SELECT 1 FROM companies c
	WHERE c.id IN (parent_id, child_id, from_id, to_id)
	  AND (c.data_status <> 'published' OR c.is_active = false)
	  AND (
	    c.is_guest_entry = true
	    OR EXISTS (SELECT 1 FROM company_entry_submissions s WHERE s.company_id = c.id)
	  )
)
AND NOT EXISTS (SELECT 1 FROM companies c WHERE c.id IN (parent_id, child_id, from_id, to_id) AND c.is_active = false)`

func TestCompanyRelationsGuardMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "company_relations_guard_test")
	stmts := []string{
		`CREATE TABLE companies (
			id bigint unsigned NOT NULL,
			name varchar(255) NOT NULL,
			is_active tinyint(1) NOT NULL DEFAULT 1,
			data_status varchar(32) NOT NULL DEFAULT 'draft',
			is_guest_entry tinyint(1) NOT NULL DEFAULT 0,
			deleted_at datetime(3) DEFAULT NULL,
			PRIMARY KEY (id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE company_entry_submissions (
			id bigint unsigned NOT NULL AUTO_INCREMENT,
			company_id bigint unsigned NOT NULL,
			PRIMARY KEY (id),
			KEY idx_ces_company_id (company_id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		// インデックスは本番と同じにする（ORDER BY が無いので、並び順は実行計画しだい）。外部キーは
		// 存在しない企業 ID の行を試すため付けない。
		`CREATE TABLE company_relations (
			id bigint unsigned NOT NULL AUTO_INCREMENT,
			parent_id bigint unsigned DEFAULT NULL,
			child_id bigint unsigned DEFAULT NULL,
			from_id bigint unsigned DEFAULT NULL,
			to_id bigint unsigned DEFAULT NULL,
			relation_type varchar(50) NOT NULL,
			is_active tinyint(1) DEFAULT 1,
			deleted_at datetime(3) DEFAULT NULL,
			PRIMARY KEY (id),
			KEY idx_company_relations_parent_id (parent_id),
			KEY idx_company_relations_child_id (child_id),
			KEY idx_company_relations_from_id (from_id),
			KEY idx_company_relations_to_id (to_id),
			KEY idx_company_relations_deleted_at (deleted_at),
			KEY idx_company_relations_active_parent (is_active, parent_id),
			KEY idx_company_relations_active_child (is_active, child_id),
			KEY idx_company_relations_active_from (is_active, from_id),
			KEY idx_company_relations_active_to (is_active, to_id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		// 1,2: 自動収集の draft（ゲスト投稿ではないので出る） 3: 公開済み
		// 4: 停止中 5: 審査前のゲスト投稿（フラグ） 6: 審査前のゲスト投稿（submissions の行だけ）
		// 7: 公開済みになったゲスト投稿（出る） 8: 公開後に却下されたゲスト投稿（停止中）
		`INSERT INTO companies (id, name, is_active, data_status, is_guest_entry) VALUES
			(1, '収集A', 1, 'draft', 0),
			(2, '収集B', 1, 'draft', 0),
			(3, '公開済み', 1, 'published', 0),
			(4, '停止中', 0, 'published', 0),
			(5, '審査前ゲスト', 1, 'draft', 1),
			(6, '審査前ゲスト（投稿行のみ）', 1, 'draft', 0),
			(7, '公開済みゲスト', 1, 'published', 1),
			(8, '却下ゲスト', 0, 'published', 1)`,
		`INSERT INTO company_entry_submissions (company_id) VALUES (6), (7), (8)`,
		// 資本関係は parent/child、取引関係は from/to だけを使う（残りの端点は NULL）。
		// 審査前のゲスト投稿と停止中の企業は、どちらも4端点すべてに一度は置く。
		`INSERT INTO company_relations (id, parent_id, child_id, from_id, to_id, relation_type, is_active, deleted_at) VALUES
			(1, 1, 2, NULL, NULL, 'capital_subsidiary', 1, NULL),
			(2, NULL, NULL, 1, 3, 'business', 1, NULL),
			(3, 1, 4, NULL, NULL, 'capital_subsidiary', 1, NULL),
			(4, NULL, NULL, 4, 2, 'business', 1, NULL),
			(5, 5, 1, NULL, NULL, 'capital_affiliate', 1, NULL),
			(6, NULL, NULL, 2, 5, 'business', 1, NULL),
			(7, 6, 3, NULL, NULL, 'capital_subsidiary', 1, NULL),
			(8, NULL, NULL, 3, 6, 'business', 1, NULL),
			(9, 7, 1, NULL, NULL, 'capital_subsidiary', 1, NULL),
			(10, NULL, NULL, 7, 3, 'business', 1, NULL),
			(11, 8, 2, NULL, NULL, 'capital_subsidiary', 1, NULL),
			(12, NULL, NULL, 1, 8, 'business', 1, NULL),
			(13, 2, 3, NULL, NULL, 'capital_subsidiary', 0, NULL),
			(14, 3, 1, NULL, NULL, 'capital_subsidiary', 1, '2026-01-01 00:00:00'),
			(15, 1, 2, 3, 7, 'business', 1, NULL),
			(16, 1, 2, 3, 5, 'business', 1, NULL),
			(17, NULL, NULL, NULL, NULL, 'business', 1, NULL),
			(18, NULL, 99, NULL, NULL, 'capital_subsidiary', 1, NULL),
			(19, 1, 5, NULL, NULL, 'capital_subsidiary', 1, NULL),
			(20, NULL, NULL, 6, 1, 'business', 1, NULL),
			(21, 4, 1, NULL, NULL, 'capital_subsidiary', 1, NULL),
			(22, NULL, NULL, 1, 4, 'business', 1, NULL)`,
	}
	for _, s := range stmts {
		if err := db.Exec(s).Error; err != nil {
			t.Fatalf("テスト用テーブルの準備に失敗: %v", err)
		}
	}
	repo := NewCompanyQueryRepository(db)

	// 書き換え前の SQL で返る id（並びは DB が返したまま）。
	before := func(t *testing.T, where string, args ...any) []uint {
		t.Helper()
		var ids []uint
		q := db.Table("company_relations").Where("is_active = ?", true).Where("deleted_at IS NULL")
		if where != "" {
			q = q.Where(where, args...)
		}
		if err := q.Where(relationsGuardBeforeSQL).Pluck("id", &ids).Error; err != nil {
			t.Fatalf("書き換え前の SQL の実行に失敗: %v", err)
		}
		return ids
	}

	// 出るのは、ゲスト投稿でない draft・公開済み・公開済みゲスト・存在しない企業ID・NULL だけを端点に持つ行。
	wantAll := []uint{1, 2, 9, 10, 15, 17, 18}
	gotAll, err := repo.GetAll()
	if err != nil {
		t.Fatalf("GetAll error = %v", err)
	}
	if got, old := relationIDs(gotAll), before(t, ""); fmt.Sprint(got) != fmt.Sprint(old) || fmt.Sprint(got) != fmt.Sprint(wantAll) {
		t.Errorf("GetAll の id = %v, 書き換え前 = %v, want %v", got, old, wantAll)
	}

	for companyID := uint(1); companyID <= 9; companyID++ {
		t.Run(fmt.Sprintf("企業%d", companyID), func(t *testing.T) {
			got, err := repo.GetByCompanyID(companyID)
			if err != nil {
				t.Fatalf("GetByCompanyID(%d) error = %v", companyID, err)
			}
			old := before(t, "parent_id = ? OR child_id = ? OR from_id = ? OR to_id = ?", companyID, companyID, companyID, companyID)
			if fmt.Sprint(relationIDs(got)) != fmt.Sprint(old) {
				t.Errorf("GetByCompanyID(%d) の id = %v, 書き換え前 = %v", companyID, relationIDs(got), old)
			}
		})
	}
}

func relationIDs(rs []models.CompanyRelation) []uint {
	ids := make([]uint, len(rs))
	for i, r := range rs {
		ids[i] = r.ID
	}
	return ids
}

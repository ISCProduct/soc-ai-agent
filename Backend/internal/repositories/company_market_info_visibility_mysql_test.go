package repositories

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
)

// 企業の市場情報は、企業詳細（GetCompanyByID）と同じ公開条件の企業だけを返す（SOCAIAGENT-963）。
// 非公開・削除済み・審査前のゲスト投稿・（ゲート有効時）登記照合前の企業は、個別の取得で nil（API は 404）、全件一覧にも出ない。
// 条件は EXISTS の生 SQL なので、実際の MySQL で確かめる。
func TestMarketInfoVisibilityMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "market_info_visibility_test")
	stmts := []string{
		`CREATE TABLE companies (
			id bigint unsigned NOT NULL,
			name varchar(255) NOT NULL,
			is_active tinyint(1) NOT NULL DEFAULT 1,
			data_status varchar(32) NOT NULL DEFAULT 'published',
			is_guest_entry tinyint(1) NOT NULL DEFAULT 0,
			registry_status varchar(32) DEFAULT NULL,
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
			market_type varchar(20) DEFAULT NULL,
			is_listed tinyint(1) NOT NULL DEFAULT 0,
			stock_code varchar(10) DEFAULT NULL,
			market_cap double DEFAULT NULL,
			listing_date varchar(20) DEFAULT NULL,
			created_at datetime(3) DEFAULT NULL,
			updated_at datetime(3) DEFAULT NULL,
			deleted_at datetime(3) DEFAULT NULL,
			PRIMARY KEY (id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`INSERT INTO companies (id, name, is_active, data_status, is_guest_entry, registry_status, deleted_at) VALUES
			(1, '公開・照合済み', 1, 'published', 0, 'verified', NULL),
			(2, '公開・未照合', 1, 'published', 0, 'unverified', NULL),
			(3, '非公開', 0, 'published', 0, 'verified', NULL),
			(4, '削除済み', 1, 'published', 0, 'verified', '2026-01-01 00:00:00'),
			(5, '審査前のゲスト投稿', 1, 'pending', 1, 'verified', NULL)`,
		`INSERT INTO company_market_info (company_id, market_type, is_listed) VALUES
			(1, 'prime', 1), (2, 'growth', 1), (3, 'prime', 1), (4, 'prime', 1), (5, 'standard', 1)`,
	}
	for _, s := range stmts {
		if err := db.Exec(s).Error; err != nil {
			t.Fatalf("テスト用テーブルの準備に失敗: %v", err)
		}
	}
	repo := NewCompanyQueryRepository(db)

	for _, tc := range []struct {
		name    string
		gate    string
		visible []uint
	}{
		{"ゲート無効", "", []uint{1, 2}},
		{"ゲート有効", "true", []uint{1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMPANY_REGISTRY_GATE", tc.gate)
			want := map[uint]bool{}
			for _, id := range tc.visible {
				want[id] = true
			}
			for id := uint(1); id <= 5; id++ {
				info, err := repo.GetMarketInfoByCompanyID(id)
				if err != nil {
					t.Fatalf("GetMarketInfoByCompanyID(%d) error = %v", id, err)
				}
				if got := info != nil; got != want[id] {
					t.Errorf("企業 %d の市場情報: 返した=%v, want %v", id, got, want[id])
				}
				if info != nil && (info.Company == nil || info.Company.ID != id) {
					t.Errorf("企業 %d の市場情報に企業が付いていない: %+v", id, info.Company)
				}
			}

			all, err := repo.GetAllMarketInfo()
			if err != nil {
				t.Fatalf("GetAllMarketInfo error = %v", err)
			}
			got := make([]uint, 0, len(all))
			for _, m := range all {
				got = append(got, m.CompanyID)
			}
			sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
			if fmt.Sprint(got) != fmt.Sprint(tc.visible) {
				t.Errorf("全件一覧の企業 = %v, want %v", got, tc.visible)
			}
		})
	}
}

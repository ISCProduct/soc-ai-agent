package repositories

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"Backend/internal/companyfetch"
	"Backend/internal/models"
)

// 登記で分かった法人番号は、取得結果と同じ UPDATE で、番号が空の行にだけ書く（PR #3545 のレビュー対応）。
// 行全体を保存しないので、取得中に企業が書いた所在地は残る。番号の保存と差分保存が別々に成否しない。
// 取得中に別の法人番号が入った行には、取得した法人の所在地を書かない。
// 合成データのみ。
func TestSaveFetchedInfoCorporateNumberMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "fetched_corporate_number_test")
	stmts := []string{
		`CREATE TABLE companies (
			id bigint unsigned NOT NULL,
			corporate_number varchar(13) DEFAULT NULL,
			location varchar(255) DEFAULT NULL,
			field_sources json DEFAULT NULL,
			source_type varchar(32) DEFAULT NULL,
			source_url varchar(512) DEFAULT NULL,
			source_fetched_at datetime(3) DEFAULT NULL,
			info_fetched_at datetime(3) DEFAULT NULL,
			last_model_used varchar(64) DEFAULT NULL,
			last_fetch_confidence varchar(16) DEFAULT NULL,
			info_prompt_version varchar(64) DEFAULT NULL,
			updated_at datetime(3) DEFAULT NULL,
			deleted_at datetime(3) DEFAULT NULL,
			PRIMARY KEY (id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		// 1: 番号なし・出所なしの所在地 / 2: 取得中に別の番号が入った / 3: 取得中に企業が所在地を書いた
		`INSERT INTO companies (id, corporate_number, location, field_sources) VALUES
			(1, '', '古い所在地', NULL),
			(2, '9000000000009', '古い所在地', NULL),
			(3, NULL, '企業が書いた所在地', JSON_OBJECT('location', 'company'))`,
	}
	for _, s := range stmts {
		if err := db.Exec(s).Error; err != nil {
			t.Fatalf("テスト用テーブルの準備に失敗: %v", err)
		}
	}
	repo := &CompanyRepository{db: db}
	for _, id := range []uint{1, 2, 3} {
		c := &models.Company{
			ID: id, CorporateNumber: "9000000000001", Location: "東京都架空区1-1",
			FieldSources: map[string]string{companyfetch.FieldLocation: companyfetch.FieldSrcHoujin},
		}
		err := repo.SaveFetchedInfo(context.Background(), c, []string{companyfetch.FieldLocation})
		if id == 2 {
			if !errors.Is(err, ErrCompanyChangedDuringFetch) {
				t.Fatalf("id=2: 別の法人番号の行は保存せずエラーにする: %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("id=%d: %v", id, err)
		}
	}

	type row struct {
		ID              uint
		CorporateNumber string
		Location        string
	}
	var rows []row
	if err := db.Raw("SELECT id, COALESCE(corporate_number, '') AS corporate_number, location FROM companies ORDER BY id").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	want := []row{
		{1, "9000000000001", "東京都架空区1-1"},
		{2, "9000000000009", "古い所在地"}, // 別法人の登記住所を書かない
		{3, "9000000000001", "企業が書いた所在地"},
	}
	for i, w := range want {
		if rows[i] != w {
			t.Errorf("id=%d: got %+v want %+v", w.ID, rows[i], w)
		}
	}
}

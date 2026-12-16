package repositories_test

// 出典つき・未確認の資本関係の保存（SOCAIAGENT-1002）。
// 実行: cd Backend && go test ./internal/repositories/ -run TestSaveUnverifiedCapitalRelation -v

import (
	"context"
	"database/sql/driver"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	mysqlDriver "github.com/go-sql-driver/mysql"

	"Backend/internal/models"
)

func unverifiedIRRelation() *models.CompanyRelation {
	parent, child := uint(1), uint(2)
	ratio := 60.0
	now := time.Now()
	return &models.CompanyRelation{
		ParentID:        &parent,
		ChildID:         &child,
		RelationType:    "capital_subsidiary",
		Ratio:           &ratio,
		SourceType:      "ir",
		SourceURL:       "https://kakuu.example.invalid/ir/group/",
		SourceExcerpt:   "株式会社架空子会社 東京都港区 出資比率 60%",
		SourceFetchedAt: &now,
	}
}

var capitalRowColumns = []string{"id", "parent_id", "child_id", "relation_type", "ratio", "description", "source_type", "verification_status", "data_import_id", "is_active"}

// saveArgsWithID は gorm の Save（全21列の UPDATE）の引数。最後の WHERE id だけを確かめる。
func saveArgsWithID(id int) []driver.Value {
	args := make([]driver.Value, 0, 22)
	for range 21 {
		args = append(args, sqlmock.AnyArg())
	}
	return append(args, id)
}

const selectPairForUpdate = "SELECT .* FROM `company_relations` .*ORDER BY id.*FOR UPDATE"

func TestSaveUnverifiedCapitalRelation(t *testing.T) {
	seed := models.SeedCapitalRelationCorporateNumbers()[0]
	tests := []struct {
		name      string
		rows      *sqlmock.Rows
		corp      [2]string // 空でなければ、列で守られない行があるときに読む親子（id 1, 2）の法人番号
		expect    func(sqlmock.Sqlmock)
		wantSaved bool
	}{
		{
			name: "シードの行（説明の末尾）は書かない",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(30, 1, 2, "capital_subsidiary", 100.0, "記載"+models.FactRelationDescSuffix, "legacy", "legacy", "", true),
			expect: func(m sqlmock.Sqlmock) { m.ExpectCommit() },
		},
		{
			name: "説明が書き換わったシードの行（法人番号の組）は書かない",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(31, 1, 2, "capital_subsidiary", 100.0, "書き換えた説明", "legacy", "legacy", "", true),
			corp:   seed,
			expect: func(m sqlmock.Sqlmock) { m.ExpectCommit() },
		},
		{
			name: "CSV 取込の行は書かない",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(32, 1, 2, "capital_subsidiary", 100.0, "", "official_company", "legacy", "import-1", true),
			expect: func(m sqlmock.Sqlmock) { m.ExpectCommit() },
		},
		{
			name: "CSV で取り込んだ IR の行は書かない",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(34, 1, 2, "capital_subsidiary", 55.0, "", "ir", "unverified", "import-2", true),
			expect: func(m sqlmock.Sqlmock) { m.ExpectCommit() },
		},
		{
			name: "以前の IR の未確認の行は更新する",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(33, 1, 2, "capital_subsidiary", 55.0, "", "ir", "unverified", "", true),
			corp: [2]string{"1111111111111", "2222222222222"},
			expect: func(m sqlmock.Sqlmock) {
				m.ExpectExec("UPDATE `company_relations`").WillReturnResult(sqlmock.NewResult(0, 1))
				m.ExpectCommit()
			},
			wantSaved: true,
		},
		{
			name: "確認済みの行があれば書かない",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(10, 1, 2, "capital_subsidiary", 100.0, "", "official_company", "verified", "", true),
			expect: func(m sqlmock.Sqlmock) { m.ExpectCommit() },
		},
		{
			name: "EDINET 由来の行があれば未確認でも書かない",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(11, 1, 2, "capital_affiliate", 40.0, "", "edinet", "unverified", "", true),
			expect: func(m sqlmock.Sqlmock) { m.ExpectCommit() },
		},
		{
			name: "逆向きでも確認済みの行があれば書かない",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(12, 2, 1, "capital_affiliate", 20.0, "", "edinet", "verified", "", true),
			expect: func(m sqlmock.Sqlmock) { m.ExpectCommit() },
		},
		{
			name: "管理者が無効にした同じ向きの行は復活させない",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(15, 1, 2, "capital_subsidiary", 100.0, "", "legacy", "legacy", "", false),
			corp:   [2]string{"1111111111111", "2222222222222"},
			expect: func(m sqlmock.Sqlmock) { m.ExpectCommit() },
		},
		{
			name: "行が無ければ作る",
			rows: sqlmock.NewRows(capitalRowColumns),
			expect: func(m sqlmock.Sqlmock) {
				m.ExpectExec("INSERT INTO `company_relations`").WillReturnResult(sqlmock.NewResult(20, 1))
				m.ExpectCommit()
			},
			wantSaved: true,
		},
		{
			name: "逆向きの推定の行は無効にして新しく作る",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(14, 2, 1, "capital_subsidiary", 100.0, "", "legacy", "legacy", "", true),
			corp: [2]string{"1111111111111", "2222222222222"},
			expect: func(m sqlmock.Sqlmock) {
				m.ExpectExec("INSERT INTO `company_relations`").WillReturnResult(sqlmock.NewResult(21, 1))
				m.ExpectExec("UPDATE `company_relations` SET `is_active`=.*WHERE id IN").
					WithArgs(false, sqlmock.AnyArg(), 14).WillReturnResult(sqlmock.NewResult(0, 1))
				m.ExpectCommit()
			},
			wantSaved: true,
		},
		{
			name: "同じ向きの推定の行は更新する",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(13, 1, 2, "capital_subsidiary", 100.0, "完全子会社", "legacy", "legacy", "", true),
			corp: [2]string{"1111111111111", "2222222222222"},
			expect: func(m sqlmock.Sqlmock) {
				m.ExpectExec("UPDATE `company_relations`").WillReturnResult(sqlmock.NewResult(0, 1))
				m.ExpectCommit()
			},
			wantSaved: true,
		},
		{
			name: "同じ向きに複数あれば同じ種別の行を更新する",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(16, 1, 2, "capital_affiliate", 30.0, "", "legacy", "legacy", "", true).
				AddRow(17, 1, 2, "capital_subsidiary", 100.0, "", "legacy", "legacy", "", true),
			corp: [2]string{"1111111111111", "2222222222222"},
			expect: func(m sqlmock.Sqlmock) {
				m.ExpectExec("UPDATE `company_relations` SET .*WHERE `company_relations`.`deleted_at` IS NULL AND `id` = ").
					WithArgs(saveArgsWithID(17)...).
					WillReturnResult(sqlmock.NewResult(0, 1))
				m.ExpectCommit()
			},
			wantSaved: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, mock := newRelationRepoTestDB(t)
			mock.ExpectBegin()
			mock.ExpectQuery(selectPairForUpdate).WillReturnRows(tt.rows)
			if tt.corp != [2]string{} {
				mock.ExpectQuery("SELECT .* FROM `companies`").
					WillReturnRows(sqlmock.NewRows([]string{"id", "corporate_number"}).AddRow(1, tt.corp[0]).AddRow(2, tt.corp[1]))
			}
			tt.expect(mock)

			saved, err := repo.SaveUnverifiedCapitalRelation(context.Background(), unverifiedIRRelation())
			if err != nil {
				t.Fatalf("SaveUnverifiedCapitalRelation: %v", err)
			}
			if saved != tt.wantSaved {
				t.Errorf("saved = %v, want %v", saved, tt.wantSaved)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("未充足の SQL 期待: %v", err)
			}
		})
	}
}

func TestSaveUnverifiedCapitalRelation_ロック待ちは1回だけ再試行(t *testing.T) {
	for _, code := range []uint16{1213, 1205} {
		t.Run("成功するまで", func(t *testing.T) {
			repo, mock := newRelationRepoTestDB(t)
			mock.ExpectBegin()
			mock.ExpectQuery(selectPairForUpdate).WillReturnError(&mysqlDriver.MySQLError{Number: code})
			mock.ExpectRollback()
			mock.ExpectBegin()
			mock.ExpectQuery(selectPairForUpdate).WillReturnRows(sqlmock.NewRows(capitalRowColumns))
			mock.ExpectExec("INSERT INTO `company_relations`").WillReturnResult(sqlmock.NewResult(20, 1))
			mock.ExpectCommit()

			saved, err := repo.SaveUnverifiedCapitalRelation(context.Background(), unverifiedIRRelation())
			if err != nil || !saved {
				t.Fatalf("saved=%v err=%v", saved, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("未充足の SQL 期待: %v", err)
			}
		})
	}
	t.Run("2回続けば諦める", func(t *testing.T) {
		repo, mock := newRelationRepoTestDB(t)
		for range 2 {
			mock.ExpectBegin()
			mock.ExpectQuery(selectPairForUpdate).WillReturnError(&mysqlDriver.MySQLError{Number: 1213})
			mock.ExpectRollback()
		}
		if _, err := repo.SaveUnverifiedCapitalRelation(context.Background(), unverifiedIRRelation()); err == nil {
			t.Fatal("2回目も失敗ならエラーを返すべき")
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("未充足の SQL 期待: %v", err)
		}
	})
}

func TestSaveUnverifiedCapitalRelation_資本関係以外は拒否(t *testing.T) {
	repo, _ := newRelationRepoTestDB(t)
	rel := unverifiedIRRelation()
	rel.RelationType = "business_partner"
	if _, err := repo.SaveUnverifiedCapitalRelation(context.Background(), rel); err == nil {
		t.Fatal("資本関係以外はエラーにすべき")
	}
}

// 自分の以前の IR の値でも、基準日が新しい値を古い基準日の値で上書きしない（EDINET の取り込みと同じ考え方）。
func TestSaveUnverifiedCapitalRelation_基準日の古い値で上書きしない(t *testing.T) {
	cols := []string{"id", "parent_id", "child_id", "relation_type", "ratio", "source_type", "source_url", "verification_status", "data_import_id", "source_as_of", "is_active"}
	newer := time.Date(2025, 6, 30, 0, 0, 0, 0, time.UTC)
	older := time.Date(2025, 3, 31, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		next      *time.Time
		wantSaved bool
	}{
		{name: "古い基準日なら書かない", next: &older},
		{name: "同じか新しい基準日なら更新する", next: &newer, wantSaved: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, mock := newRelationRepoTestDB(t)
			mock.ExpectBegin()
			mock.ExpectQuery(selectPairForUpdate).WillReturnRows(sqlmock.NewRows(cols).
				AddRow(40, 1, 2, "capital_subsidiary", 55.0, "ir", "https://kakuu.example.invalid/ir/", "unverified", "", newer, true))
			mock.ExpectQuery("SELECT .* FROM `companies`").
				WillReturnRows(sqlmock.NewRows([]string{"id", "corporate_number"}).AddRow(1, "1111111111111").AddRow(2, "2222222222222"))
			if tt.wantSaved {
				mock.ExpectExec("UPDATE `company_relations`").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			mock.ExpectCommit()
			rel := unverifiedIRRelation()
			rel.SourceAsOf = tt.next
			saved, err := repo.SaveUnverifiedCapitalRelation(context.Background(), rel)
			if err != nil || saved != tt.wantSaved {
				t.Fatalf("saved=%v err=%v, want %v", saved, err, tt.wantSaved)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("未充足の SQL 期待: %v", err)
			}
		})
	}
}

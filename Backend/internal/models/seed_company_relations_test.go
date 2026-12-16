package models

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func TestSeedCompanyRelations_AddsVerifiedRelationsWhenFactsAlreadyExist(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	gdb, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      db,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm: %v", err)
	}

	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `company_relations` SET `deleted_at`").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `company_relations`").
		WillReturnRows(sqlmock.NewRows([]string{"count(*)"}).AddRow(2))

	// Existing public facts must not prevent later verified additions from
	// being inserted. The company rows already exist in the catalog.
	for _, spec := range supplementalFactCapitalRelations {
		for _, company := range []struct {
			id   uint
			name string
			num  string
		}{
			{id: 1615, name: spec.parentName, num: spec.parentCorpNum},
			{id: 1398, name: spec.childName, num: spec.childCorpNum},
		} {
			mock.ExpectQuery("SELECT .* FROM `companies`").
				WillReturnRows(sqlmock.NewRows([]string{"id", "name", "corporate_number"}).
					AddRow(company.id, company.name, company.num))
		}
		mock.ExpectQuery("SELECT .* FROM `company_relations`").
			WillReturnRows(sqlmock.NewRows([]string{"id"}))
		mock.ExpectBegin()
		mock.ExpectExec("INSERT INTO `company_relations`").
			WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit()
	}

	if err := seedCompanyRelations(gdb); err != nil {
		t.Fatalf("seedCompanyRelations: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestEnsureCompanyByCorporateNumber_UsesExistingRow(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	gdb, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      db,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm: %v", err)
	}

	mock.ExpectQuery("SELECT .* FROM `companies`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "corporate_number"}).
			AddRow(7180301018923, "トヨタテクニカルディベロップメント株式会社", "7180301018923"))

	id, err := ensureCompanyByCorporateNumber(gdb, "7180301018923", "トヨタテクニカルディベロップメント株式会社")
	if err != nil {
		t.Fatalf("ensureCompanyByCorporateNumber: %v", err)
	}
	if id != 7180301018923 {
		t.Fatalf("expected id 7180301018923, got %d", id)
	}
}

// シードの投入は、出典を確かめた行（EDINET・確認済み CSV。SourceRank 2）と、より確かな値に無効にされた行を
// 書き換えない・有効に戻さない（SOCAIAGENT-1001）。
func TestUpsertFactRelations_KeepsVerifiedAndInactiveRows(t *testing.T) {
	spec := supplementalFactCapitalRelations[0]
	bspec := factBusinessRelations[0]
	tests := []struct {
		name     string
		status   string
		active   bool
		business bool
		want     bool // 書き換えるか
	}{
		{"資本: 確認済みの行は触らない", "verified", true, false, false},
		{"資本: 無効の行は有効に戻さない", "legacy", false, false, false},
		{"資本: 推定の行はシードの値に書き換える", "legacy", true, false, true},
		{"取引: 確認済みの行は触らない", "verified", true, true, false},
		{"取引: 無効の行は有効に戻さない", "legacy", false, true, false},
		{"取引: 推定の行はシードの値に書き換える", "legacy", true, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			gdb, err := gorm.Open(mysql.New(mysql.Config{Conn: db, SkipInitializeWithVersion: true}), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			for i := range 2 {
				mock.ExpectQuery("SELECT .* FROM `companies`").
					WillReturnRows(sqlmock.NewRows([]string{"id", "name", "corporate_number"}).AddRow(i+1, "架空", "1"))
			}
			mock.ExpectQuery("SELECT .* FROM `company_relations`").
				WillReturnRows(sqlmock.NewRows([]string{"id", "verification_status", "source_type", "is_active", "description"}).
					AddRow(9, tt.status, "edinet", tt.active, "EDINET の値"))
			if tt.want {
				mock.ExpectBegin()
				mock.ExpectExec("UPDATE `company_relations`").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			}
			if tt.business {
				err = upsertFactBusinessRelation(gdb, bspec)
			} else {
				err = upsertFactCapitalRelation(gdb, spec)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("expectations: %v", err)
			}
		})
	}
}

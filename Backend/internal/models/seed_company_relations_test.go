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
			relType := spec.relationType
			if tt.business {
				relType = bspec.relationType
				if relType == "" {
					relType = "business_partner"
				}
			}
			cols := []string{"id", "parent_id", "child_id", "from_id", "to_id", "relation_type", "verification_status", "source_type", "is_active", "description"}
			row := sqlmock.NewRows(cols)
			if tt.business {
				row.AddRow(9, nil, nil, 1, 2, relType, tt.status, "edinet", tt.active, "EDINET の値")
			} else {
				row.AddRow(9, 1, 2, nil, nil, relType, tt.status, "edinet", tt.active, "EDINET の値")
			}
			mock.ExpectQuery("SELECT .* FROM `company_relations`").WillReturnRows(row)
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

// 同じ2社に EDINET などの確認済み（SourceRank 2）の資本関係があれば、種別・向きが違ってもシードは何も書かない（SOCAIAGENT-1001 の再テスト）。
func TestUpsertFactCapitalRelation_SkipsPairWithVerifiedRow(t *testing.T) {
	spec := supplementalFactCapitalRelations[0]
	for name, row := range map[string][]any{
		"別種別":  {9, 1, 2, "capital_affiliate", "verified"},
		"逆向き":  {9, 2, 1, "capital_affiliate", "verified"},
		"同じ種別": {9, 1, 2, spec.relationType, "verified"},
	} {
		t.Run(name, func(t *testing.T) {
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
			// 同じ2社の資本関係を、両方向・全種別でまとめて読む
			mock.ExpectQuery("SELECT .* FROM `company_relations` WHERE .*\\(parent_id = \\? AND child_id = \\?\\) OR \\(parent_id = \\? AND child_id = \\?\\)\\) AND relation_type LIKE \\?").
				WillReturnRows(sqlmock.NewRows([]string{"id", "parent_id", "child_id", "relation_type", "verification_status", "source_type", "is_active"}).
					AddRow(row[0], row[1], row[2], row[3], row[4], "edinet", true))
			if err := upsertFactCapitalRelation(gdb, spec); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("expectations: %v", err)
			}
		})
	}
}

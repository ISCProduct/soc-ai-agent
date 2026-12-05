package main

import (
	"testing"

	"Backend/internal/models"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestDuplicateCorporateNumbers(t *testing.T) {
	companies := []models.Company{
		{CorporateNumber: "1111111111111"},
		{CorporateNumber: "2222222222222"},
		{CorporateNumber: "2222222222222"},
		{CorporateNumber: ""},
		{CorporateNumber: ""},
	}

	got := duplicateCorporateNumbers(companies)
	if _, found := got["2222222222222"]; !found {
		t.Fatal("duplicate corporate number was not marked ambiguous")
	}
	if _, found := got["1111111111111"]; found {
		t.Fatal("unique corporate number was marked ambiguous")
	}
	if _, found := got[""]; found {
		t.Fatal("empty corporate numbers must not be treated as duplicates")
	}
}

func TestHasAmbiguousRelationEndpoint(t *testing.T) {
	ambiguous := map[string]struct{}{"3180301014273": {}}
	cases := []struct {
		name string
		row  relationRow
		want bool
	}{
		{
			name: "capital relation with ambiguous parent",
			row:  relationRow{RelationType: "capital_subsidiary", ParentNumber: "3180301014273", ChildNumber: "5180301014305"},
			want: true,
		},
		{
			name: "business relation with ambiguous destination",
			row:  relationRow{RelationType: "business_partner", FromNumber: "1111111111111", ToNumber: "3180301014273"},
			want: true,
		},
		{
			name: "unique endpoints remain eligible",
			row:  relationRow{RelationType: "capital_subsidiary", ParentNumber: "1111111111111", ChildNumber: "5180301014305"},
			want: false,
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasAmbiguousRelationEndpoint(tt.row, ambiguous); got != tt.want {
				t.Fatalf("hasAmbiguousRelationEndpoint() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPrepareImportSkipsAmbiguousRelationAndPreservesUniqueRelation(t *testing.T) {
	db, mock := newImportPlanTestDB(t)
	mock.ExpectQuery("SELECT \\* FROM `companies` WHERE corporate_number IN ").
		WillReturnRows(sqlmock.NewRows([]string{"id", "corporate_number", "deleted_at"}).
			AddRow(1, "3180301014273", nil).
			AddRow(2, "3180301014273", nil).
			AddRow(3, "5180301014305", nil).
			AddRow(4, "1111111111111", nil))
	mock.ExpectQuery("SELECT \\* FROM `company_relations` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "parent_id", "child_id", "from_id", "to_id", "relation_type", "deleted_at"}))

	plan, err := prepareImport(db, nil, []relationRow{
		{RelationType: "capital_subsidiary", ParentNumber: "3180301014273", ChildNumber: "5180301014305"},
		{RelationType: "capital_subsidiary", ParentNumber: "5180301014305", ChildNumber: "1111111111111"},
	}, "test-import")
	if err != nil {
		t.Fatalf("prepareImport() error = %v", err)
	}
	if plan.RelationAmbiguousSkipped != 1 || plan.RelationSkipped != 1 {
		t.Fatalf("ambiguous relations skipped = %d (total skipped %d), want 1", plan.RelationAmbiguousSkipped, plan.RelationSkipped)
	}
	if len(plan.RelationCreates) != 1 || plan.RelationCreates[0].Key.ParentNumber != "5180301014305" {
		t.Fatalf("unique relation plan = %#v, want exactly the unambiguous relation", plan.RelationCreates)
	}
	if plan.Errors != 0 {
		t.Fatalf("plan.Errors = %d, want 0 for ambiguous relation endpoints", plan.Errors)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestPrepareImportErrorsOnAmbiguousCompanyRow(t *testing.T) {
	db, mock := newImportPlanTestDB(t)
	mock.ExpectQuery("SELECT \\* FROM `companies` WHERE corporate_number IN ").
		WillReturnRows(sqlmock.NewRows([]string{"id", "corporate_number", "deleted_at"}).
			AddRow(1, "3180301014273", nil).
			AddRow(2, "3180301014273", nil))

	plan, err := prepareImport(db, []companyRow{{CorporateNumber: "3180301014273"}}, nil, "test-import")
	if err != nil {
		t.Fatalf("prepareImport() error = %v", err)
	}
	if plan.Errors != 1 {
		t.Fatalf("plan.Errors = %d, want 1", plan.Errors)
	}
	if len(plan.CompanyCreates) != 0 || len(plan.CompanyUpdates) != 0 {
		t.Fatalf("ambiguous company was scheduled for mutation: creates=%d updates=%d", len(plan.CompanyCreates), len(plan.CompanyUpdates))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func newImportPlanTestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{
		DisableAutomaticPing: true,
		Logger:               gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}
	return db, mock
}

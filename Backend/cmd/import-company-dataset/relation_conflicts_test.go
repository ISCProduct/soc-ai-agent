package main

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestPrepareImportSkipsUnresolvedAndDuplicatedRelations(t *testing.T) {
	db, mock := newImportPlanTestDB(t)
	mock.ExpectQuery("SELECT \\* FROM `companies` WHERE corporate_number IN ").
		WillReturnRows(sqlmock.NewRows([]string{"id", "corporate_number", "deleted_at"}).
			AddRow(1, "1111111111111", nil).
			AddRow(2, "2222222222222", nil))
	mock.ExpectQuery("SELECT \\* FROM `company_relations` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "from_id", "to_id", "relation_type", "deleted_at"}).
			AddRow(10, 1, 2, "business_partner", nil).
			AddRow(11, 1, 2, "business_partner", nil))

	plan, err := prepareImport(db, nil, []relationRow{
		{RelationType: "business_partner", FromNumber: "3333333333333", ToNumber: "1111111111111"},
		{RelationType: "business_partner", FromNumber: "1111111111111", ToNumber: "2222222222222"},
	}, "test-import")
	if err != nil {
		t.Fatalf("prepareImport() error = %v", err)
	}
	if plan.Errors != 0 {
		t.Fatalf("plan.Errors = %d, want 0 because only relation rows are unresolved or duplicated", plan.Errors)
	}
	if plan.RelationSkipped != 2 || len(plan.RelationUnresolved) != 1 || len(plan.RelationConflicts) != 1 {
		t.Fatalf("relation skips = total:%d unresolved:%d duplicated:%d, want 2/1/1", plan.RelationSkipped, len(plan.RelationUnresolved), len(plan.RelationConflicts))
	}
	if len(plan.RelationCreates) != 0 || len(plan.RelationUpdates) != 0 {
		t.Fatalf("unsafe relations were scheduled for mutation: creates=%d updates=%d", len(plan.RelationCreates), len(plan.RelationUpdates))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

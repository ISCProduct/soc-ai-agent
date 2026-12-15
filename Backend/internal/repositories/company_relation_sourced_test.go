package repositories_test

// 出典つき・未確認の資本関係の保存（SOCAIAGENT-1002）。
// 実行: cd Backend && go test ./internal/repositories/ -run TestSaveUnverifiedCapitalRelation -v

import (
	"context"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"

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
		SourceURL:       "https://example.co.jp/ir/group/",
		SourceExcerpt:   "株式会社サンプル子 東京都港区 60%",
		SourceFetchedAt: &now,
	}
}

var capitalRowColumns = []string{"id", "parent_id", "child_id", "relation_type", "ratio", "description", "source_type", "verification_status", "is_active"}

func TestSaveUnverifiedCapitalRelation(t *testing.T) {
	tests := []struct {
		name      string
		rows      *sqlmock.Rows
		expect    func(sqlmock.Sqlmock)
		wantSaved bool
	}{
		{
			name: "確認済みの行があれば書かない",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(10, 1, 2, "capital_subsidiary", 100.0, "", "official_company", "verified", true),
			expect:    func(m sqlmock.Sqlmock) { m.ExpectCommit() },
			wantSaved: false,
		},
		{
			name: "EDINET 由来の行があれば未確認でも書かない",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(11, 1, 2, "capital_affiliate", 40.0, "", "edinet", "unverified", true),
			expect:    func(m sqlmock.Sqlmock) { m.ExpectCommit() },
			wantSaved: false,
		},
		{
			name: "逆向きでも確認済みの行があれば書かない",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(12, 2, 1, "capital_affiliate", 20.0, "", "edinet", "verified", true),
			expect:    func(m sqlmock.Sqlmock) { m.ExpectCommit() },
			wantSaved: false,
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
			name: "逆向きの推定の行は書き換えず新しく作る",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(14, 2, 1, "capital_subsidiary", 100.0, "", "legacy", "legacy", true),
			expect: func(m sqlmock.Sqlmock) {
				m.ExpectExec("INSERT INTO `company_relations`").WillReturnResult(sqlmock.NewResult(21, 1))
				m.ExpectCommit()
			},
			wantSaved: true,
		},
		{
			name: "同じ向きの推定の行は更新する",
			rows: sqlmock.NewRows(capitalRowColumns).
				AddRow(13, 1, 2, "capital_subsidiary", 100.0, "完全子会社", "legacy", "legacy", true),
			expect: func(m sqlmock.Sqlmock) {
				m.ExpectExec("UPDATE `company_relations`").WillReturnResult(sqlmock.NewResult(0, 1))
				m.ExpectCommit()
			},
			wantSaved: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, mock := newRelationRepoTestDB(t)
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT .* FROM `company_relations` .*FOR UPDATE").WillReturnRows(tt.rows)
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

func TestSaveUnverifiedCapitalRelation_資本関係以外は拒否(t *testing.T) {
	repo, _ := newRelationRepoTestDB(t)
	rel := unverifiedIRRelation()
	rel.RelationType = "business_partner"
	if _, err := repo.SaveUnverifiedCapitalRelation(context.Background(), rel); err == nil {
		t.Fatal("資本関係以外はエラーにすべき")
	}
}

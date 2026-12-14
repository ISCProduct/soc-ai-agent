package school_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"Backend/internal/repositories"
	"Backend/internal/services/school"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

// SOCAIAGENT-984 のレビュー指摘: 正規化した重複の確認と書き込みを別々にすると、同じ学園へ
// 「情報科学 専門学校」と「情報科学専門学校」を同時に登録したとき両方通る。
// 学園の行を FOR UPDATE でロックしてから、確認と書き込みを同じトランザクションで行う（同じ学園への書き込みを直列にする）。
// sqlmock は既定で期待した順にしか一致しないので、クエリの順番がそのまま固定される。

const (
	lockOrgSQL     = "SELECT `id` FROM `organizations` WHERE `organizations`.`id` = \\? ORDER BY `organizations`.`id` LIMIT \\? FOR UPDATE"
	schoolNamesSQL = "SELECT `id`,`name` FROM `schools` WHERE organization_id = \\?$" // 件数で打ち切らない（LIMIT が無い）
)

func TestSchoolService_Create_LocksOrganizationBeforeCheckAndInsert(t *testing.T) {
	db, m := newSchoolTestDB(t)
	svc := school.NewSchoolService(repositories.NewSchoolRepository(db), nil)

	m.ExpectBegin()
	m.ExpectQuery(lockOrgSQL).WithArgs(uint(7), 1).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
	m.ExpectQuery(schoolNamesSQL).WithArgs(uint(7)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(3, "横浜デジタルアーツ専門学校"))
	m.ExpectExec("INSERT INTO `schools`").WillReturnResult(sqlmock.NewResult(9, 1))
	m.ExpectCommit()

	created, err := svc.Create(context.Background(), school.CreateSchoolInput{OrganizationID: 7, Name: "情報科学専門学校"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if created.ID != 9 {
		t.Fatalf("created.ID = %d, want 9", created.ID)
	}
	if err := m.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql: %v", err)
	}
}

func TestSchoolService_Create_ChecksAllSchoolsBeyond1000(t *testing.T) {
	db, m := newSchoolTestDB(t)
	svc := school.NewSchoolService(repositories.NewSchoolRepository(db), nil)

	rows := sqlmock.NewRows([]string{"id", "name"})
	for i := range 1000 {
		rows.AddRow(i+1, fmt.Sprintf("学校%d", i+1))
	}
	rows.AddRow(1001, "情報科学 専門学校") // 1,001校目に正規化して同じ名前がある

	m.ExpectBegin()
	m.ExpectQuery(lockOrgSQL).WithArgs(uint(7), 1).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
	m.ExpectQuery(schoolNamesSQL).WithArgs(uint(7)).WillReturnRows(rows)
	m.ExpectRollback()

	if _, err := svc.Create(context.Background(), school.CreateSchoolInput{OrganizationID: 7, Name: "情報科学専門学校"}); !errors.Is(err, school.ErrSchoolNameDuplicate) {
		t.Fatalf("err = %v, want ErrSchoolNameDuplicate", err)
	}
	if err := m.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql: %v", err)
	}
}

func TestSchoolService_Create_OrganizationMissingIsNotFound(t *testing.T) {
	db, m := newSchoolTestDB(t)
	svc := school.NewSchoolService(repositories.NewSchoolRepository(db), nil)

	m.ExpectBegin()
	m.ExpectQuery(lockOrgSQL).WithArgs(uint(7), 1).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	m.ExpectRollback()

	if _, err := svc.Create(context.Background(), school.CreateSchoolInput{OrganizationID: 7, Name: "情報科学専門学校"}); !errors.Is(err, school.ErrOrganizationNotFound) {
		t.Fatalf("err = %v, want ErrOrganizationNotFound", err)
	}
	if err := m.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql: %v", err)
	}
}

func TestSchoolService_UpdateName_LocksOrganizationBeforeCheckAndUpdate(t *testing.T) {
	db, m := newSchoolTestDB(t)
	svc := school.NewSchoolService(repositories.NewSchoolRepository(db), nil)
	schoolRow := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "organization_id", "name", "status"}).AddRow(3, 7, "旧名", "active")
	}

	m.ExpectQuery("SELECT \\* FROM `schools` WHERE `schools`.`id` = \\?").WillReturnRows(schoolRow())
	m.ExpectBegin()
	m.ExpectQuery(lockOrgSQL).WithArgs(uint(7), 1).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
	// ロックを取ってから読み直す（ロック前に読んだ値で上書きしない）
	m.ExpectQuery("SELECT \\* FROM `schools` WHERE `schools`.`id` = \\?").WillReturnRows(schoolRow())
	m.ExpectQuery(schoolNamesSQL).WithArgs(uint(7)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(3, "旧名").AddRow(4, "横浜デジタルアーツ専門学校"))
	m.ExpectExec("UPDATE `schools` SET").WillReturnResult(sqlmock.NewResult(0, 1))
	m.ExpectCommit()

	got, err := svc.UpdateName(context.Background(), 3, "新しい名前")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Name != "新しい名前" {
		t.Fatalf("name = %q", got.Name)
	}
	if err := m.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql: %v", err)
	}
}

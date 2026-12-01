package repositories_test

import (
	"context"
	"errors"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/internal/models"
	"Backend/internal/repositories"
)

func newSchoolAppRepo(t *testing.T) (*repositories.SchoolCompanyApplicationRepository, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	return repositories.NewSchoolCompanyApplicationRepository(db), mock
}

// TestHasPending_FiltersByStatus は pending だけを数えることを検証する。
// status を条件から落とすと、却下済み申請でも重複扱いになり再申請できなくなる。
func TestHasPending_FiltersByStatus(t *testing.T) {
	repo, mock := newSchoolAppRepo(t)
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `school_company_applications` WHERE school_id = \\? AND company_id = \\? AND status = \\?").
		WithArgs(uint(3), uint(7), models.SchoolCompanyApplicationPending).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	ok, err := repo.HasPending(3, 7)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ok {
		t.Error("want pending exists")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestListByCompany_ScopedByCompany は自社の申請だけを引くことを検証する（越境防止）。
func TestListByCompany_ScopedByCompany(t *testing.T) {
	repo, mock := newSchoolAppRepo(t)
	mock.ExpectQuery("SELECT \\* FROM `school_company_applications` WHERE company_id = \\?").
		WithArgs(uint(7)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "school_id", "company_id", "status"}).AddRow(1, 3, 7, "pending"))

	apps, err := repo.ListByCompany(7)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(apps) != 1 || apps[0].CompanyID != 7 {
		t.Errorf("apps = %+v", apps)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestListBySchool_FiltersByStatus は status 指定時に絞ることを検証する。
func TestListBySchool_FiltersByStatus(t *testing.T) {
	repo, mock := newSchoolAppRepo(t)
	mock.ExpectQuery("SELECT \\* FROM `school_company_applications` WHERE school_id = \\? AND status = \\?").
		WithArgs(uint(3), models.SchoolCompanyApplicationPending).
		WillReturnRows(sqlmock.NewRows([]string{"id", "school_id", "company_id", "status"}).AddRow(1, 3, 7, "pending"))

	apps, err := repo.ListBySchool(3, models.SchoolCompanyApplicationPending)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(apps) != 1 {
		t.Errorf("apps = %+v", apps)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestListBySchool_NoStatus は status 空文字なら全件（status 条件なし）を検証する。
func TestListBySchool_NoStatus(t *testing.T) {
	repo, mock := newSchoolAppRepo(t)
	mock.ExpectQuery("SELECT \\* FROM `school_company_applications` WHERE school_id = \\? ORDER BY").
		WithArgs(uint(3)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "school_id", "company_id", "status"}))

	if _, err := repo.ListBySchool(3, ""); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestUpdateStatus は承認待ちのときだけ status と reviewed_by を更新することを検証する。
// 承認待ちでなければ ErrStatusConflict（承認と却下が同時に走っても後勝ちにしない）。
func TestUpdateStatus(t *testing.T) {
	tests := []struct {
		name     string
		affected int64
		wantErr  error
	}{
		{"承認待ちなら更新", 1, nil},
		{"既に処理済みなら競合", 0, repositories.ErrStatusConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, mock := newSchoolAppRepo(t)
			mock.ExpectBegin()
			mock.ExpectExec("UPDATE `school_company_applications` SET .* WHERE id = \\? AND status = \\?").
				WithArgs(uint(99), models.SchoolCompanyApplicationRejected, sqlmock.AnyArg(), uint(10), models.SchoolCompanyApplicationPending).
				WillReturnResult(sqlmock.NewResult(0, tt.affected))
			mock.ExpectCommit()

			err := repo.UpdateStatus(10, models.SchoolCompanyApplicationRejected, 99)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestApprove_Transaction は状態更新と承認済みリスト追加を1つのトランザクションで行うことを検証する。
// 承認待ちでなくなっていたら追加せずロールバックし、追加が失敗したら状態の更新も戻す。
func TestApprove_Transaction(t *testing.T) {
	updateSQL := "UPDATE `school_company_applications` SET .* WHERE id = \\? AND status = \\?"
	insertSQL := "INSERT INTO `school_company_approvals`"
	tests := []struct {
		name    string
		setup   func(sqlmock.Sqlmock)
		wantErr error
		anyErr  bool
	}{
		{"成功", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec(updateSQL).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec(insertSQL).WillReturnResult(sqlmock.NewResult(1, 1))
			m.ExpectCommit()
		}, nil, false},
		{"既に承認済みリストにあってもべき等", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec(updateSQL).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec(insertSQL).WillReturnError(&mysqldriver.MySQLError{Number: 1062})
			m.ExpectCommit()
		}, nil, false},
		{"他の人が先に処理していたら追加せずロールバック", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec(updateSQL).WillReturnResult(sqlmock.NewResult(0, 0))
			m.ExpectRollback()
		}, repositories.ErrStatusConflict, false},
		{"追加が失敗したら状態もロールバック", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec(updateSQL).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec(insertSQL).WillReturnError(errors.New("db down"))
			m.ExpectRollback()
		}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, mock := newSchoolAppRepo(t)
			tt.setup(mock)
			err := repo.Approve(context.Background(), 10, 99, &models.SchoolCompanyApproval{SchoolID: 3, CompanyID: 7})
			switch {
			case tt.anyErr:
				if err == nil {
					t.Fatal("expected error")
				}
			case !errors.Is(err, tt.wantErr):
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

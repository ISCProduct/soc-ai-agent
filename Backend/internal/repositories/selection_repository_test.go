package repositories_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	gomysql "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/internal/models"
	"Backend/internal/repositories"
)

func newSelectionRepo(t *testing.T) (*repositories.SelectionRepository, sqlmock.Sqlmock) {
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
	return repositories.NewSelectionRepository(db), mock
}

// TestSaveStageMove は、読んだ後に他の更新が先に入ったら ErrStageConflict を返すことを検証する（SOCAIAGENT-911）。
func TestSaveStageMove(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		affected  int64
		insertErr error
		wantErr   error
	}{
		{"今の行を閉じて次を足す", 1, nil, nil},
		{"今の行が既に閉じられていたら競合", 0, nil, repositories.ErrStageConflict},
		{"同じ段階が既にあれば競合", 1, &gomysql.MySQLError{Number: 1062}, repositories.ErrStageConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, mock := newSelectionRepo(t)
			mock.ExpectBegin()
			mock.ExpectExec("UPDATE `application_stages` SET .* WHERE id = \\? AND application_id = \\? AND result = \\?").
				WithArgs(sqlmock.AnyArg(), "passed", uint(2), uint(5), "pending").
				WillReturnResult(sqlmock.NewResult(0, tt.affected))
			if tt.affected == 0 {
				mock.ExpectRollback()
			} else {
				ins := mock.ExpectExec("INSERT INTO `application_stages`")
				if tt.insertErr != nil {
					ins.WillReturnError(tt.insertErr)
					mock.ExpectRollback()
				} else {
					ins.WillReturnResult(sqlmock.NewResult(3, 1))
					mock.ExpectCommit()
				}
			}

			err := repo.SaveStageMove(context.Background(), 5, 2, "passed", []models.ApplicationStage{
				{ApplicationID: 5, Stage: "second", Result: "pending"},
			}, now)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestCreateInterview_所属学園が分からなければ保存しない は organization_id=0 の行を作らないことを検証する。
func TestCreateInterview_所属学園が分からなければ保存しない(t *testing.T) {
	repo, mock := newSelectionRepo(t)
	mock.ExpectQuery("SELECT `organization_id` FROM `users` WHERE id = \\?").
		WithArgs(uint(7)).
		WillReturnRows(sqlmock.NewRows([]string{"organization_id"}))

	err := repo.CreateInterview(context.Background(), &models.SelectionInterview{ApplicationID: 5}, 7)
	// INSERT まで進むと sqlmock の「想定外の実行」エラーになるため、文言で区別する。
	if err == nil || !strings.Contains(err.Error(), "所属学園") {
		t.Fatalf("所属が分からないのに保存に進んだ: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// 行が無い応募（既存の応募）を初めて進めるときは UPDATE を出さず INSERT だけにする。
func TestSaveStageMove_行が無い応募はINSERTだけ(t *testing.T) {
	repo, mock := newSelectionRepo(t)
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `application_stages`").WillReturnResult(sqlmock.NewResult(1, 2))
	mock.ExpectCommit()

	err := repo.SaveStageMove(context.Background(), 5, 0, "passed", []models.ApplicationStage{
		{ApplicationID: 5, Stage: "screening", Result: "passed"},
		{ApplicationID: 5, Stage: "first", Result: "pending"},
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// 行がある応募を不合格にするときは UPDATE だけにする（空の INSERT を出さない）。
func TestSaveStageMove_不合格はUPDATEだけ(t *testing.T) {
	repo, mock := newSelectionRepo(t)
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `application_stages` SET").
		WithArgs(sqlmock.AnyArg(), "rejected", uint(3), uint(5), "pending").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	if err := repo.SaveStageMove(context.Background(), 5, 3, "rejected", nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// 学生の所属学園をその時点の値で写して保存する。
func TestCreateInterview_所属学園を写す(t *testing.T) {
	repo, mock := newSelectionRepo(t)
	mock.ExpectQuery("SELECT `organization_id` FROM `users` WHERE id = \\?").
		WithArgs(uint(7)).
		WillReturnRows(sqlmock.NewRows([]string{"organization_id"}).AddRow(4))
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `selection_interviews`").
		WithArgs(uint(4), uint(5), "first", sqlmock.AnyArg(), "zoom", "https://zoom.us/j/1", sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(9, 1))
	mock.ExpectCommit()

	iv := &models.SelectionInterview{ApplicationID: 5, Stage: "first", ScheduledAt: time.Now(), MeetingProvider: "zoom", MeetingURL: "https://zoom.us/j/1"}
	if err := repo.CreateInterview(context.Background(), iv, 7); err != nil {
		t.Fatal(err)
	}
	if iv.OrganizationID != 4 {
		t.Errorf("organization_id = %d", iv.OrganizationID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

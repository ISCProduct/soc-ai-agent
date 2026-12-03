package repositories_test

import (
	"errors"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"

	"Backend/internal/repositories"
)

// TestUpdateStatus_ExpectedStatus は読んだときの状態を条件に更新することを検証する。
// 確認後に学生の辞退などで状態が変わっていたら ErrStatusConflict を返し、上書きしない。
func TestUpdateStatus_ExpectedStatus(t *testing.T) {
	tests := []struct {
		name     string
		affected int64
		wantErr  error
	}{
		{"状態が変わっていなければ更新", 1, nil},
		{"状態が変わっていたら競合", 0, repositories.ErrStatusConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, mock, _ := newAppStatusRepo(t)
			mock.ExpectBegin()
			mock.ExpectExec("UPDATE `user_application_statuses` SET .* WHERE id = \\? AND status = \\?").
				WithArgs("offered", sqlmock.AnyArg(), sqlmock.AnyArg(), uint(5), "interviewing").
				WillReturnResult(sqlmock.NewResult(0, tt.affected))
			mock.ExpectCommit()

			err := repo.UpdateStatus(5, "interviewing", "offered", nil)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

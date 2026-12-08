package application

import (
	"strings"
	"testing"

	"Backend/internal/repositories"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

// TestUpdateStatus_ConflictWhenChangedAfterRead は、状態を読んだあとに別の人が変えていたら
// application_status_conflict を返し、上書きしないことを検証する（SOCAIAGENT-738）。
// 例: 企業が「内定」にする確認を通った直後に学生が辞退すると、条件付き UPDATE が 0 件になる。
func TestUpdateStatus_ConflictWhenChangedAfterRead(t *testing.T) {
	db, mock := newSQLMockDB(t)
	s := &ApplicationService{appRepo: repositories.NewUserApplicationStatusRepository(db)}

	mock.ExpectQuery("SELECT \\* FROM `user_application_statuses`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "company_id", "status"}).
			AddRow(5, 1, 10, "interview_in_progress"))
	mock.ExpectQuery("SELECT \\* FROM `companies`").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(10))
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `user_application_statuses` SET .* WHERE id = \\? AND status = \\?").
		WithArgs("offered", sqlmock.AnyArg(), sqlmock.AnyArg(), uint(5), "interview_in_progress").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	_, err := s.UpdateStatus(5, 0, "offered", nil, true)
	if err == nil || !strings.HasPrefix(err.Error(), "application_status_conflict:") {
		t.Fatalf("err = %v, want application_status_conflict", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql: %v", err)
	}
}

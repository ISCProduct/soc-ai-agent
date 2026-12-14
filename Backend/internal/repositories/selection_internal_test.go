package repositories

import (
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/internal/models"
)

func newInternalMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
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
	return db, mock
}

// 退会時の削除は、その学生の応募にぶら下がる行だけを消す（SOCAIAGENT-911）。
// user_id の条件が落ちると全員分が消えるため、SQL と引数を固定する。
func TestDeleteByUserApplications_本人の応募だけ(t *testing.T) {
	for _, m := range []struct {
		model any
		table string
	}{
		{&models.SelectionInterview{}, "selection_interviews"},
		{&models.ApplicationStage{}, "application_stages"},
	} {
		t.Run(m.table, func(t *testing.T) {
			db, mock := newInternalMockDB(t)
			mock.ExpectBegin()
			mock.ExpectExec("DELETE FROM `" + m.table + "` WHERE application_id IN \\(SELECT `id` FROM `user_application_statuses` WHERE user_id = \\?\\)").
				WithArgs(uint(7)).
				WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			if err := db.Transaction(func(tx *gorm.DB) error { return deleteByUserApplications(tx, 7, m.model) }); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// 学園を移ったら、本選考の面接の organization_id も応募経由で付け替える。
func TestReassignUserScopedOrganizationID_面接も付け替える(t *testing.T) {
	db, mock := newInternalMockDB(t)
	mock.MatchExpectationsInOrder(true)
	mock.ExpectBegin()
	for _, table := range []string{"chat_messages", "user_weight_scores", "interview_sessions", "interview_videos", "resume_documents", "es_reviews"} {
		mock.ExpectExec("UPDATE `" + table + "` SET `organization_id`").WillReturnResult(sqlmock.NewResult(0, 0))
	}
	mock.ExpectExec("UPDATE `selection_interviews` SET `organization_id`=\\?,`updated_at`=\\? WHERE application_id IN \\(SELECT `id` FROM `user_application_statuses` WHERE user_id = \\?\\)").
		WithArgs(uint(3), sqlmock.AnyArg(), uint(7)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := db.Transaction(func(tx *gorm.DB) error { return reassignUserScopedOrganizationID(tx, 7, 3) }); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

package repositories

import (
	"context"
	"errors"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

// SOCAIAGENT-988: 移し替えの途中（最後の費用の明細の付け替え）で失敗したら、利用者・メンバーシップ・データの付け替えも全部戻す。
func TestOrganizationRepository_MoveUserFromDefault_RollsBackOnFailure(t *testing.T) {
	db, mock := newEmailDomainLockTestDB(t)
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `users` SET").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE `organization_memberships` SET").WillReturnResult(sqlmock.NewResult(0, 1))
	for _, table := range []string{"chat_messages", "user_weight_scores", "interview_sessions", "interview_videos", "resume_documents", "es_reviews"} {
		mock.ExpectExec("UPDATE `" + table + "` SET").WillReturnResult(sqlmock.NewResult(0, 1))
	}
	mock.ExpectExec("UPDATE `selection_interviews` SET").WillReturnResult(sqlmock.NewResult(0, 1))
	boom := errors.New("boom")
	mock.ExpectExec("UPDATE `api_call_logs` SET").WillReturnError(boom)
	mock.ExpectRollback()

	moved, err := NewOrganizationRepository(db).MoveUserFromDefault(context.Background(), 7, 10, nil)
	if !errors.Is(err, boom) || moved {
		t.Fatalf("moved=%v err=%v, want 失敗して false", moved, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

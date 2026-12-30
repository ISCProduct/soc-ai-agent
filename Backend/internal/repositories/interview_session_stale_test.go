package repositories

import (
	"context"
	"errors"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 期限切れの検索は、進行中・閾値より前の開始・未削除だけを古い順に上限件数まで（SOCAIAGENT-1061）。
func TestListStaleInProgress(t *testing.T) {
	before := time.Date(2026, 12, 24, 11, 0, 0, 0, time.UTC)
	db, mock := newMockDB(t)
	mock.ExpectQuery("SELECT \\* FROM `interview_sessions` WHERE status = \\? AND started_at < \\? AND deleted_at IS NULL ORDER BY started_at ASC, id ASC LIMIT \\?").
		WithArgs("in_progress", before, 100).
		WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(3, "in_progress").AddRow(5, "in_progress"))

	got, err := NewInterviewSessionRepository(db).ListStaleInProgress(context.Background(), before, 100)

	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, uint(3), got[0].ID)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// 条件付き更新は in_progress の行だけを変え、更新件数で勝ち負けを返す。
func TestMarkFinishedIfInProgress(t *testing.T) {
	endedAt := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	const q = "UPDATE `interview_sessions` SET `ended_at`=\\?,`status`=\\?,`updated_at`=\\? WHERE id = \\? AND status = \\? AND deleted_at IS NULL"
	tests := []struct {
		name    string
		result  func(sqlmock.Sqlmock)
		want    bool
		wantErr bool
	}{
		{
			name:   "1行更新できたら勝ち",
			result: func(m sqlmock.Sqlmock) { m.ExpectExec(q).WillReturnResult(sqlmock.NewResult(0, 1)) },
			want:   true,
		},
		{
			name:   "0行なら既に誰かが閉じた",
			result: func(m sqlmock.Sqlmock) { m.ExpectExec(q).WillReturnResult(sqlmock.NewResult(0, 0)) },
			want:   false,
		},
		{
			name:    "DBエラーはそのまま返す",
			result:  func(m sqlmock.Sqlmock) { m.ExpectExec(q).WillReturnError(errors.New("db down")) },
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock := newMockDB(t)
			mock.ExpectBegin()
			tt.result(mock)
			if tt.wantErr {
				mock.ExpectRollback()
			} else {
				mock.ExpectCommit()
			}

			got, err := NewInterviewSessionRepository(db).MarkFinishedIfInProgress(context.Background(), 7, endedAt)

			if tt.wantErr {
				assert.Error(t, err)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.want, got)
			}
			assert.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

// 開始の条件付き更新は finished の行を変えない（SOCAIAGENT-1060）。
func TestMarkStartedIfNotFinished(t *testing.T) {
	startedAt := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	const q = "UPDATE `interview_sessions` SET `started_at`=\\?,`status`=\\?,`updated_at`=\\? WHERE id = \\? AND status <> \\? AND deleted_at IS NULL"
	for name, rows := range map[string]int64{"更新できたら true": 1, "finished なら false": 0} {
		t.Run(name, func(t *testing.T) {
			db, mock := newMockDB(t)
			mock.ExpectBegin()
			mock.ExpectExec(q).WithArgs(startedAt, "in_progress", sqlmock.AnyArg(), 7, "finished").WillReturnResult(sqlmock.NewResult(0, rows))
			mock.ExpectCommit()

			got, err := NewInterviewSessionRepository(db).MarkStartedIfNotFinished(context.Background(), 7, startedAt)

			require.NoError(t, err)
			assert.Equal(t, rows == 1, got)
			assert.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

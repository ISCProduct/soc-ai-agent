package repositories_test

import (
	"context"
	"regexp"
	"testing"
	"time"

	"Backend/internal/models"
	"Backend/internal/repositories"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// SOCAIAGENT-603: 予定の通知の設定・メールの宛先・退会手続き中の除外。

func TestNotificationRepository_Create_重複はfalse(t *testing.T) {
	db, mock := newTestDB(t)
	repo := repositories.NewNotificationRepository(db)
	key := "schedule-day:1:100"

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `notifications`.*ON DUPLICATE KEY UPDATE").WillReturnResult(sqlmock.NewResult(10, 1))
	mock.ExpectCommit()
	created, err := repo.Create(&models.Notification{UserID: 1, Kind: "deadline", Title: "t", DedupeKey: &key})
	require.NoError(t, err)
	assert.True(t, created)

	// 同じ dedupe_key：値が変わらないので影響行数 0 → 作っていない
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `notifications`.*ON DUPLICATE KEY UPDATE").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	created, err = repo.Create(&models.Notification{UserID: 1, Kind: "deadline", Title: "t", DedupeKey: &key})
	require.NoError(t, err)
	assert.False(t, created)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestNotificationRepository_ScheduleEventsBetween_退会手続き中を除く(t *testing.T) {
	db, mock := newTestDB(t)
	repo := repositories.NewNotificationRepository(db)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `schedule_events` WHERE (scheduled_at >= ? AND scheduled_at < ?) AND user_id IN (SELECT `id` FROM `users` WHERE withdrawn_at IS NULL")).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id"}).AddRow(1, 5))
	now := time.Now()
	got, err := repo.ScheduleEventsBetween(now, now.Add(time.Hour))
	require.NoError(t, err)
	assert.Len(t, got, 1)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestNotificationRepository_NotificationSettings(t *testing.T) {
	db, mock := newTestDB(t)
	repo := repositories.NewNotificationRepository(db)

	// 行が無ければ初期値（前日・当日オン、メールオフ）
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `notification_settings` WHERE user_id = ?")).
		WithArgs(5, 1).WillReturnRows(sqlmock.NewRows([]string{"user_id"}))
	got, err := repo.NotificationSettings(context.Background(), 5)
	require.NoError(t, err)
	assert.Equal(t, models.DefaultNotificationSetting(5), got)

	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `notification_settings` WHERE user_id = ?")).
		WithArgs(5, 1).WillReturnRows(sqlmock.NewRows([]string{"user_id", "schedule_day_before", "schedule_same_day", "schedule_email"}).AddRow(5, false, true, true))
	got, err = repo.NotificationSettings(context.Background(), 5)
	require.NoError(t, err)
	assert.False(t, got.ScheduleDayBefore)
	assert.True(t, got.ScheduleEmail)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestNotificationRepository_SaveNotificationSettings_上書き(t *testing.T) {
	db, mock := newTestDB(t)
	repo := repositories.NewNotificationRepository(db)
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("ON DUPLICATE KEY UPDATE `schedule_day_before`=VALUES(`schedule_day_before`),`schedule_same_day`=VALUES(`schedule_same_day`),`schedule_email`=VALUES(`schedule_email`),`updated_at`=VALUES(`updated_at`)")).
		WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectCommit()
	require.NoError(t, repo.SaveNotificationSettings(context.Background(), &models.NotificationSetting{UserID: 5, ScheduleEmail: true, UpdatedAt: time.Now()}))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestNotificationRepository_ReminderEmail(t *testing.T) {
	cols := []string{"id", "email", "email_verified_at", "withdrawn_at"}
	verified := time.Now()
	cases := []struct {
		name         string
		rows         *sqlmock.Rows
		wantEmail    string
		wantVerified bool
	}{
		{"認証済み", sqlmock.NewRows(cols).AddRow(5, "s@example.com", verified, nil), "s@example.com", true},
		{"未認証", sqlmock.NewRows(cols).AddRow(5, "s@example.com", nil, nil), "s@example.com", false},
		{"退会済みは送らない", sqlmock.NewRows(cols).AddRow(5, "s@example.com", verified, verified), "", false},
		{"いない", sqlmock.NewRows(cols), "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db, mock := newTestDB(t)
			repo := repositories.NewNotificationRepository(db)
			mock.ExpectQuery(regexp.QuoteMeta("SELECT `id`,`email`,`email_verified_at`,`withdrawn_at` FROM `users` WHERE id = ?")).WillReturnRows(c.rows)
			email, ok, err := repo.ReminderEmail(context.Background(), 5)
			require.NoError(t, err)
			assert.Equal(t, c.wantEmail, email)
			assert.Equal(t, c.wantVerified, ok)
		})
	}
}

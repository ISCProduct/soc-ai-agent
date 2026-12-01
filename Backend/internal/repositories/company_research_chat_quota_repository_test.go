package repositories

import (
	"context"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 確認（行ロックつきの SELECT）と加算を1つのトランザクションで行い、上限に達していたら加算しない（SOCAIAGENT-724）。
func TestResearchChatQuotaRepository_Reserve(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		used int
		want bool
	}{
		{"上限未満なら1つ増やす", 29, true},
		{"上限に達していたら増やさない", 30, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() { _ = sqlDB.Close() })
			db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
				&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
			require.NoError(t, err)

			mock.ExpectBegin()
			mock.ExpectExec("INSERT INTO `company_research_chat_quotas`").WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectQuery("SELECT \\* FROM `company_research_chat_quotas` WHERE .* FOR UPDATE").
				WillReturnRows(sqlmock.NewRows([]string{"user_id", "quota_date", "used", "updated_at"}).AddRow(7, day, tt.used, day))
			if tt.want {
				mock.ExpectExec("UPDATE `company_research_chat_quotas` SET `updated_at`=.*,`used`=used \\+ 1").
					WillReturnResult(sqlmock.NewResult(0, 1))
			}
			mock.ExpectCommit()

			got, err := NewResearchChatQuotaRepository(db).Reserve(context.Background(), 7, day, 30)
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

// JST 0時を渡しても Create と SELECT が同じ暦日になること（本番の record not found 再発防止）。
func TestResearchChatQuotaRepository_Reserve_JSTMidnightUsesCalendarDate(t *testing.T) {
	jst := time.FixedZone("JST", 9*60*60)
	day := time.Date(2026, 11, 29, 0, 0, 0, 0, jst) // UTC では 11/28 15:00
	require.Equal(t, "2026-11-28", day.UTC().Format("2006-01-02"))

	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)

	wantDate := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	mock.ExpectBegin()
	// INSERT の値に 2026-11-29（暦日 UTC 0時）が入り、JST→UTC 変換の 11/28 になっていないこと
	mock.ExpectExec("INSERT INTO `company_research_chat_quotas`").
		WithArgs(7, wantDate, 0, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT \\* FROM `company_research_chat_quotas` WHERE .* FOR UPDATE").
		WithArgs(7, "2026-11-29", 1).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "quota_date", "used", "updated_at"}).
			AddRow(7, wantDate, 0, time.Now()))
	mock.ExpectExec("UPDATE `company_research_chat_quotas` SET `updated_at`=.*,`used`=used \\+ 1").
		WithArgs(sqlmock.AnyArg(), 7, "2026-11-29").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	got, err := NewResearchChatQuotaRepository(db).Reserve(context.Background(), 7, day, 30)
	require.NoError(t, err)
	require.True(t, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

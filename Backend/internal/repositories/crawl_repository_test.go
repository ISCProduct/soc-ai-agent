package repositories

import (
	"context"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/internal/models"
)

// 定期取得の実行権（GET_LOCK）。取れたタスクだけが実行し、必ず解放する（SOCAIAGENT-723）。
func TestCrawlRepository_WithRunLock(t *testing.T) {
	tests := []struct {
		name       string
		lockResult any
		wantCalled bool
	}{
		{"取得できれば実行して解放する", int64(1), true},
		{"他のタスクが実行中なら実行しない", int64(0), false},
		{"NULL（エラー）なら実行しない", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() { _ = sqlDB.Close() })
			db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
				&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
			require.NoError(t, err)

			mock.ExpectQuery("SELECT GET_LOCK").
				WithArgs("crawl_run_due_sources").
				WillReturnRows(sqlmock.NewRows([]string{"GET_LOCK"}).AddRow(tt.lockResult))
			if tt.wantCalled {
				mock.ExpectExec("SELECT RELEASE_LOCK").
					WithArgs("crawl_run_due_sources").
					WillReturnResult(sqlmock.NewResult(0, 0))
			}

			called := false
			acquired, err := NewCrawlRepository(db).WithRunLock(context.Background(), func() { called = true })
			require.NoError(t, err)
			require.Equal(t, tt.wantCalled, acquired)
			require.Equal(t, tt.wantCalled, called)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

// クロール対象を止めたまま作る（is_active=false）・日曜（schedule_day=0）を指定したとき、ゼロ値がそのまま保存されること。
// モデルの gorm:"default:..." のせいで省かれると、止めたつもりの IR の取り込みが自動実行され AI の費用がかかる（SOCAIAGENT-1002）。
func TestCrawlRepository_SourceKeepsZeroValues(t *testing.T) {
	newRepo := func(t *testing.T) (*CrawlRepository, sqlmock.Sqlmock) {
		sqlDB, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() { _ = sqlDB.Close() })
		db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
			&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, err)
		return NewCrawlRepository(db), mock
	}
	src := func() *models.CrawlSource {
		return &models.CrawlSource{Name: "IR", TargetType: "ir_capital_relations", ScheduleType: "weekly", ScheduleDay: 0, ScheduleTime: "03:00", IsActive: false}
	}

	t.Run("作成", func(t *testing.T) {
		// gorm は INSERT で既定値のある列のゼロ値を既定値（true / 1）に置き換えるので、同じトランザクションで書き直す
		repo, mock := newRepo(t)
		mock.ExpectBegin()
		mock.ExpectExec("INSERT INTO `crawl_sources`").WillReturnResult(sqlmock.NewResult(7, 1))
		mock.ExpectExec("UPDATE `crawl_sources` SET `is_active`=\\?,`schedule_day`=\\? WHERE `id` = \\?").
			WithArgs(false, 0, 7).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		s := src()
		require.NoError(t, repo.CreateSource(s))
		require.False(t, s.IsActive)
		require.Zero(t, s.ScheduleDay)
		require.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("止めたまま・日曜以外なら止まったことを書き直す", func(t *testing.T) {
		repo, mock := newRepo(t)
		mock.ExpectBegin()
		mock.ExpectExec("INSERT INTO `crawl_sources`").WillReturnResult(sqlmock.NewResult(10, 1))
		mock.ExpectExec("UPDATE `crawl_sources` SET `is_active`=\\?,`schedule_day`=\\? WHERE `id` = \\?").
			WithArgs(false, 2, 10).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		s := src()
		s.ScheduleDay = 2
		require.NoError(t, repo.CreateSource(s))
		require.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("動かすが日曜なら日曜を書き直す", func(t *testing.T) {
		repo, mock := newRepo(t)
		mock.ExpectBegin()
		mock.ExpectExec("INSERT INTO `crawl_sources`").WillReturnResult(sqlmock.NewResult(9, 1))
		mock.ExpectExec("UPDATE `crawl_sources` SET `is_active`=\\?,`schedule_day`=\\? WHERE `id` = \\?").
			WithArgs(true, 0, 9).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		s := src()
		s.IsActive = true
		require.NoError(t, repo.CreateSource(s))
		require.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("動かす・日曜以外なら書き直さない", func(t *testing.T) {
		repo, mock := newRepo(t)
		mock.ExpectBegin()
		mock.ExpectExec("INSERT INTO `crawl_sources`").WillReturnResult(sqlmock.NewResult(8, 1))
		mock.ExpectCommit()
		s := src()
		s.IsActive, s.ScheduleDay = true, 3
		require.NoError(t, repo.CreateSource(s))
		require.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("更新", func(t *testing.T) {
		repo, mock := newRepo(t)
		s := src()
		s.ID = 3
		mock.ExpectBegin()
		any := sqlmock.AnyArg()
		mock.ExpectExec("UPDATE `crawl_sources` SET `name`=\\?,`target_type`=\\?,`source_type`=\\?,`source_url`=\\?,`schedule_type`=\\?,`schedule_day`=\\?,`schedule_time`=\\?,`is_active`=\\?,").
			WithArgs(any, any, any, any, any, 0, any, false, any, any, any, any, any, uint(3)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		require.NoError(t, repo.UpdateSource(s))
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

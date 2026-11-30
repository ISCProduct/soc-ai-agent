package repositories

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"Backend/internal/models"

	mysqlDriver "github.com/go-sql-driver/mysql"
	gormMySQL "gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// 送信待ちの SQL（重複時の更新・SKIP LOCKED・revision 条件）は sqlmock では確かめられないので、
// 本物の MySQL 8 にマイグレーションを当てて確かめる（SOCAIAGENT-830）。
func TestCalendarSyncJobsMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newCalendarSyncMySQLTestDB(t, dsn)
	ctx := context.Background()
	schedules := NewScheduleRepository(db)
	jobs := NewCalendarSyncJobRepository(db)
	load := func(scheduleID uint) *models.CalendarSyncJob {
		var job models.CalendarSyncJob
		if err := db.Where("schedule_id = ?", scheduleID).Take(&job).Error; err != nil {
			return nil
		}
		return &job
	}
	newEvent := func() *models.ScheduleEvent {
		return &models.ScheduleEvent{UserID: 1, CompanyName: "テスト株式会社", Stage: "1次面接", ScheduledAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	}

	t.Run("作成・更新で1行にまとまり、最初の ID が残る。予定の Google ID は上書きしない", func(t *testing.T) {
		ev := newEvent()
		if err := schedules.CreateWithCalendarSync(ctx, ev, "aaaa"); err != nil {
			t.Fatal(err)
		}
		if err := schedules.SetGoogleEventID(ctx, ev.ID, "g1"); err != nil {
			t.Fatal(err)
		}
		ev.Title, ev.GoogleCalendarEventID = "二次", "" // 古い写しで更新しても g1 は消えない
		if err := schedules.UpdateWithCalendarSync(ctx, ev, "bbbb"); err != nil {
			t.Fatal(err)
		}
		job := load(ev.ID)
		if job == nil || job.Revision != 2 || *job.GoogleEventID != "aaaa" {
			t.Fatalf("job = %+v", job)
		}
		got, _ := schedules.FindByID(ev.ID)
		if got.GoogleCalendarEventID != "g1" || got.Title != "二次" {
			t.Fatalf("予定 = %+v", got)
		}
		// 削除は保存済みの Google の ID で置き換える
		if err := schedules.DeleteWithCalendarSync(ctx, ev.ID, 1, "g1"); err != nil {
			t.Fatal(err)
		}
		if job := load(ev.ID); job.Revision != 3 || *job.GoogleEventID != "g1" {
			t.Fatalf("削除後の job = %+v", job)
		}
	})

	t.Run("削除の ID が空なら作成時の ID が残る", func(t *testing.T) {
		ev := newEvent()
		if err := schedules.CreateWithCalendarSync(ctx, ev, "cccc"); err != nil {
			t.Fatal(err)
		}
		if err := schedules.DeleteWithCalendarSync(ctx, ev.ID, 1, ""); err != nil {
			t.Fatal(err)
		}
		if job := load(ev.ID); *job.GoogleEventID != "cccc" {
			t.Fatalf("job = %+v", job)
		}
	})

	db.Exec("DELETE FROM calendar_sync_jobs")

	t.Run("確保中は拾わず、処理中に編集があれば行を残して確保だけ外す", func(t *testing.T) {
		ev := newEvent()
		if err := schedules.CreateWithCalendarSync(ctx, ev, "dddd"); err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		claimed, err := jobs.ClaimDue(ctx, now, 10, time.Minute)
		if err != nil || len(claimed) != 1 {
			t.Fatalf("claimed = %v, %v", claimed, err)
		}
		if again, _ := jobs.ClaimDue(ctx, now, 10, time.Minute); len(again) != 0 {
			t.Fatalf("確保中の行を拾った: %v", again)
		}
		if one, _ := jobs.ClaimBySchedule(ctx, ev.ID, now, time.Minute); one != nil {
			t.Fatalf("確保中の行を拾った: %v", one)
		}
		if err := schedules.UpdateWithCalendarSync(ctx, ev, "eeee"); err != nil { // 処理中の編集
			t.Fatal(err)
		}
		if err := jobs.Done(ctx, claimed[0]); err != nil {
			t.Fatal(err)
		}
		job := load(ev.ID)
		if job == nil || job.LockedUntil != nil {
			t.Fatalf("編集があったのに行が消えた、または確保が残った: %+v", job)
		}
		// 最新の revision で Done すれば消える
		latest, _ := jobs.ClaimBySchedule(ctx, ev.ID, time.Now(), time.Minute)
		if latest == nil {
			t.Fatal("確保を外したのに拾えない")
		}
		if err := jobs.Done(ctx, *latest); err != nil {
			t.Fatal(err)
		}
		if load(ev.ID) != nil {
			t.Fatal("Done で行が消えていない")
		}
	})

	t.Run("やり直しとあきらめ、連携し直しで拾い直す", func(t *testing.T) {
		ev := newEvent()
		_ = schedules.CreateWithCalendarSync(ctx, ev, "ffff")
		job, _ := jobs.ClaimBySchedule(ctx, ev.ID, time.Now(), time.Minute)
		next := time.Now().Add(time.Hour)
		if err := jobs.Retry(ctx, *job, next, "503"); err != nil {
			t.Fatal(err)
		}
		if got := load(ev.ID); got.Attempts != 1 || got.LockedUntil != nil || got.NextAttemptAt.Before(time.Now().Add(50*time.Minute)) {
			t.Fatalf("Retry 後 = %+v", got)
		}
		if due, _ := jobs.ClaimDue(ctx, time.Now(), 10, time.Minute); len(due) != 0 {
			t.Fatalf("待ち時間の前に拾った: %v", due)
		}
		if err := jobs.Fail(ctx, *load(ev.ID), time.Now(), "400"); err != nil {
			t.Fatal(err)
		}
		if due, _ := jobs.ClaimDue(ctx, time.Now().Add(2*time.Hour), 10, time.Minute); len(due) != 0 {
			t.Fatalf("あきらめた行を拾った: %v", due)
		}
		if err := jobs.RetryFailedForUser(ctx, 1, time.Now()); err != nil {
			t.Fatal(err)
		}
		if due, _ := jobs.ClaimDue(ctx, time.Now(), 10, time.Minute); len(due) != 1 {
			t.Fatalf("連携し直しても拾わない: %v", due)
		}
		_ = jobs.Fail(ctx, *load(ev.ID), time.Now().Add(-31*24*time.Hour), "old")
		if err := jobs.PurgeFailed(ctx, time.Now().Add(-30*24*time.Hour)); err != nil {
			t.Fatal(err)
		}
		if load(ev.ID) != nil {
			t.Fatal("古いあきらめた行が消えていない")
		}
	})

	db.Exec("DELETE FROM calendar_sync_jobs")

	t.Run("2つのタスクが同時に確保しても同じ行を取らない", func(t *testing.T) {
		for range 20 {
			_ = schedules.CreateWithCalendarSync(ctx, newEvent(), "gggg")
		}
		var mu sync.Mutex
		seen := map[uint]int{}
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				got, err := jobs.ClaimDue(ctx, time.Now(), 20, time.Minute)
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				for _, j := range got {
					seen[j.ID]++
				}
			}()
		}
		wg.Wait()
		for id, n := range seen {
			if n > 1 {
				t.Fatalf("行 %d を %d 回確保した", id, n)
			}
		}
		if len(seen) != 20 {
			t.Fatalf("確保した行 = %d, want 20", len(seen))
		}
	})
}

func newCalendarSyncMySQLTestDB(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	config, err := mysqlDriver.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("TEST_MYSQL_DSN の解析に失敗: %v", err)
	}
	config.DBName = ""
	config.ParseTime = true
	config.MultiStatements = true
	adminDB, err := sql.Open("mysql", config.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	suffix := make([]byte, 8)
	_, _ = rand.Read(suffix)
	name := fmt.Sprintf("calendar_sync_test_%x", suffix)
	if _, err := adminDB.Exec("CREATE DATABASE `" + name + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		t.Fatal(err)
	}
	config.DBName = name
	db, err := gorm.Open(gormMySQL.New(gormMySQL.Config{DSN: config.FormatDSN()}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		_, _ = adminDB.Exec("DROP DATABASE `" + name + "`")
		_ = adminDB.Close()
	})
	up, err := os.ReadFile("../../migrations/20261130233000_create_calendar_sync_jobs.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"CREATE TABLE users (id bigint unsigned NOT NULL AUTO_INCREMENT PRIMARY KEY)",
		"INSERT INTO users (id) VALUES (1)",
		`CREATE TABLE schedule_events (
			id bigint unsigned NOT NULL AUTO_INCREMENT PRIMARY KEY, user_id bigint unsigned NOT NULL,
			company_name varchar(255) NOT NULL, stage varchar(50) NOT NULL, title varchar(255) DEFAULT NULL,
			scheduled_at datetime(3) NOT NULL, notes text, google_calendar_event_id varchar(255) DEFAULT NULL,
			created_at datetime(3) DEFAULT NULL, updated_at datetime(3) DEFAULT NULL)`,
		string(up),
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("テーブルの作成に失敗: %v", err)
		}
	}
	return db
}

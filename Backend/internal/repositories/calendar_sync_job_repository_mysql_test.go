package repositories

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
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
	// load は行を読む。行が無ければ nil。検索の失敗は「行が無い」と区別してテストを落とす。
	load := func(t *testing.T, scheduleID uint) *models.CalendarSyncJob {
		t.Helper()
		var job models.CalendarSyncJob
		err := db.Where("schedule_id = ?", scheduleID).Take(&job).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			t.Fatalf("送信待ちの検索に失敗: %v", err)
		}
		return &job
	}
	// claimNone は、確保できる行が無いこと（エラーではないこと）を確かめる。
	claimNone := func(t *testing.T, got []models.CalendarSyncJob, err error, why string) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: 確保に失敗: %v", why, err)
		}
		if len(got) != 0 {
			t.Fatalf("%s: %v", why, got)
		}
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
		job := load(t, ev.ID)
		if job == nil || job.Revision != 2 || *job.GoogleEventID != "aaaa" {
			t.Fatalf("job = %+v", job)
		}
		got, _ := schedules.FindByID(ev.ID)
		if got.GoogleCalendarEventID != "g1" || got.Title != "二次" {
			t.Fatalf("予定 = %+v", got)
		}
		// 削除は予定に保存済みの Google の ID で置き換える
		if err := schedules.DeleteWithCalendarSync(ctx, ev.ID, 1); err != nil {
			t.Fatal(err)
		}
		if job := load(t, ev.ID); job.Revision != 3 || *job.GoogleEventID != "g1" {
			t.Fatalf("削除後の job = %+v", job)
		}
	})

	t.Run("削除の ID が空なら作成時の ID が残る", func(t *testing.T) {
		ev := newEvent()
		if err := schedules.CreateWithCalendarSync(ctx, ev, "cccc"); err != nil {
			t.Fatal(err)
		}
		if err := schedules.DeleteWithCalendarSync(ctx, ev.ID, 1); err != nil {
			t.Fatal(err)
		}
		if job := load(t, ev.ID); *job.GoogleEventID != "cccc" {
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
		again, err := jobs.ClaimDue(ctx, now, 10, time.Minute)
		claimNone(t, again, err, "確保中の行を拾った")
		if one, err := jobs.ClaimBySchedule(ctx, ev.ID, now, time.Minute); err != nil || one != nil {
			t.Fatalf("確保中の行を拾った: %v, %v", one, err)
		}
		if err := schedules.UpdateWithCalendarSync(ctx, ev, "eeee"); err != nil { // 処理中の編集
			t.Fatal(err)
		}
		if err := jobs.Done(ctx, claimed[0]); err != nil {
			t.Fatal(err)
		}
		job := load(t, ev.ID)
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
		if load(t, ev.ID) != nil {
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
		if got := load(t, ev.ID); got.Attempts != 1 || got.LockedUntil != nil || got.NextAttemptAt.Before(time.Now().Add(50*time.Minute)) {
			t.Fatalf("Retry 後 = %+v", got)
		}
		due, err := jobs.ClaimDue(ctx, time.Now(), 10, time.Minute)
		claimNone(t, due, err, "待ち時間の前に拾った")
		if err := jobs.Fail(ctx, *load(t, ev.ID), time.Now(), "400"); err != nil {
			t.Fatal(err)
		}
		due, err = jobs.ClaimDue(ctx, time.Now().Add(2*time.Hour), 10, time.Minute)
		claimNone(t, due, err, "あきらめた行を拾った")
		if err := jobs.RetryFailedForUser(ctx, 1, time.Now()); err != nil {
			t.Fatal(err)
		}
		if due, err := jobs.ClaimDue(ctx, time.Now(), 10, time.Minute); err != nil || len(due) != 1 {
			t.Fatalf("連携し直しても拾わない: %v, %v", due, err)
		}
		_ = jobs.Fail(ctx, *load(t, ev.ID), time.Now().Add(-31*24*time.Hour), "old")
		if err := jobs.PurgeFailed(ctx, time.Now().Add(-30*24*time.Hour)); err != nil {
			t.Fatal(err)
		}
		if load(t, ev.ID) != nil {
			t.Fatal("古いあきらめた行が消えていない")
		}
	})

	t.Run("期限切れで別のタスクが確保し直したら、古いタスクの結果で確保を外さない", func(t *testing.T) {
		ev := newEvent()
		if err := schedules.CreateWithCalendarSync(ctx, ev, "hhhh"); err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		a, err := jobs.ClaimBySchedule(ctx, ev.ID, now, time.Minute)
		if err != nil || a == nil {
			t.Fatalf("a = %v, %v", a, err)
		}
		// A の期限が切れたあとに B が確保し直す
		b, err := jobs.ClaimBySchedule(ctx, ev.ID, now.Add(2*time.Minute), time.Minute)
		if err != nil || b == nil {
			t.Fatalf("b = %v, %v", b, err)
		}
		bUntil := *load(t, ev.ID).LockedUntil
		// 処理中の編集のあと A が終わる（Done・Retry とも）
		if err := schedules.UpdateWithCalendarSync(ctx, ev, "iiii"); err != nil {
			t.Fatal(err)
		}
		if err := jobs.Done(ctx, *a); err != nil {
			t.Fatal(err)
		}
		if err := jobs.Retry(ctx, *a, now, "old"); err != nil {
			t.Fatal(err)
		}
		got := load(t, ev.ID)
		if got == nil || got.LockedUntil == nil || !got.LockedUntil.Equal(bUntil) || got.Attempts != 0 {
			t.Fatalf("A の結果で B の確保が外れた、または書き換わった: %+v", got)
		}
		// 編集がなくても、A の Done で B の処理中の行を消さない
		db.Exec("DELETE FROM calendar_sync_jobs WHERE schedule_id = ?", ev.ID)
		ev2 := newEvent()
		_ = schedules.CreateWithCalendarSync(ctx, ev2, "jjjj")
		now2 := time.Now()
		a2, err := jobs.ClaimBySchedule(ctx, ev2.ID, now2, time.Minute)
		if err != nil || a2 == nil {
			t.Fatalf("a2 = %v, %v", a2, err)
		}
		if b2, err := jobs.ClaimBySchedule(ctx, ev2.ID, now2.Add(2*time.Minute), time.Minute); err != nil || b2 == nil {
			t.Fatalf("b2 = %v, %v", b2, err)
		}
		if err := jobs.Done(ctx, *a2); err != nil {
			t.Fatal(err)
		}
		if load(t, ev2.ID) == nil {
			t.Fatal("A の Done で B の処理中の行が消えた")
		}
	})

	t.Run("削除は、その時点で予定に保存されている Google の ID を使う", func(t *testing.T) {
		ev := newEvent()
		if err := schedules.CreateWithCalendarSync(ctx, ev, "kkkk"); err != nil {
			t.Fatal(err)
		}
		// 削除する側が古い予定（ID なし）を読んだあと、送信する側が作成を終えて行を消す
		job, _ := jobs.ClaimBySchedule(ctx, ev.ID, time.Now(), time.Minute)
		if err := schedules.SetGoogleEventID(ctx, ev.ID, "g9"); err != nil {
			t.Fatal(err)
		}
		if err := jobs.Done(ctx, *job); err != nil {
			t.Fatal(err)
		}
		if err := schedules.DeleteWithCalendarSync(ctx, ev.ID, 1); err != nil {
			t.Fatal(err)
		}
		if got := load(t, ev.ID); got == nil || got.GoogleEventID == nil || *got.GoogleEventID != "g9" {
			t.Fatalf("削除の送信待ちに保存済みの ID が入っていない: %+v", got)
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
	t.Cleanup(func() { _ = adminDB.Close() })
	suffix := make([]byte, 8)
	_, _ = rand.Read(suffix)
	name := fmt.Sprintf("calendar_sync_test_%x", suffix)
	if _, err := adminDB.Exec("CREATE DATABASE `" + name + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		t.Fatal(err)
	}
	// Cleanup は後に登録したものから走る。接続を閉じてから DB を消す。
	t.Cleanup(func() { _, _ = adminDB.Exec("DROP DATABASE `" + name + "`") })
	config.DBName = name
	db, err := gorm.Open(gormMySQL.New(gormMySQL.Config{DSN: config.FormatDSN()}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	up, err := os.ReadFile("../../migrations/20261212100000_create_calendar_sync_jobs.up.sql")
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

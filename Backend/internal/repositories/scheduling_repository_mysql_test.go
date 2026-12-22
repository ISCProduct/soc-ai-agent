package repositories

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"Backend/internal/models"
)

// 実 MySQL で、面接の日程調整の保存・確定の条件付き UPDATE・面接官の押さえを確かめる（SOCAIAGENT-923）。
func newSchedulingMySQLRepo(t *testing.T) *SchedulingRepository {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	db := newIsolatedMySQLTestDB(t, dsn, "scheduling")
	// 外部キーの参照先だけ用意する。
	for _, ddl := range []string{
		"CREATE TABLE companies (id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT, PRIMARY KEY (id)) ENGINE=InnoDB",
		"CREATE TABLE company_users (id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT, PRIMARY KEY (id)) ENGINE=InnoDB",
		"CREATE TABLE user_application_statuses (id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT, PRIMARY KEY (id)) ENGINE=InnoDB",
		"CREATE TABLE selection_interviews (id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT, PRIMARY KEY (id)) ENGINE=InnoDB",
		"INSERT INTO companies (id) VALUES (1)",
		"INSERT INTO company_users (id) VALUES (7), (8)",
		"INSERT INTO user_application_statuses (id) VALUES (100), (101)",
		"INSERT INTO selection_interviews (id) VALUES (55)",
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"create_calendar_connections", "create_company_scheduling_settings", "create_scheduling_requests", "create_scheduling_slots"} {
		files, err := filepath.Glob("../../migrations/*_" + name + ".up.sql")
		if err != nil || len(files) != 1 {
			t.Fatalf("マイグレーションが見つからない: %v %v", files, err)
		}
		ddl, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(string(ddl)).Error; err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	return NewSchedulingRepository(db)
}

func newRequest(appID uint, hash string, now time.Time) *models.SchedulingRequest {
	by := uint(7)
	return &models.SchedulingRequest{CompanyID: 1, ApplicationID: appID, CreatedBy: &by, Stage: "first", DurationMin: 60,
		InterviewerIDs: []uint{7, 8}, TokenHash: hash, Status: models.SchedulingStatusOpen, CreatedAt: now, UpdatedAt: now}
}

func TestSchedulingMySQL_依頼の保存と確定(t *testing.T) {
	repo := newSchedulingMySQLRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	slots := []models.SchedulingSlot{{StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour)}, {StartAt: now.Add(3 * time.Hour), EndAt: now.Add(4 * time.Hour)}}
	old := newRequest(100, strings.Repeat("a", 64), now)
	if err := repo.CreateRequest(ctx, old, slots); err != nil {
		t.Fatal(err)
	}
	// 同じ応募で作り直すと、古い依頼は取り消しになる
	req := newRequest(100, strings.Repeat("b", 64), now)
	if err := repo.CreateRequest(ctx, req, []models.SchedulingSlot{{StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.FindRequest(ctx, old.ID); got.Status != models.SchedulingStatusCancelled {
		t.Fatalf("古い依頼が取り消されていない: %s", got.Status)
	}
	got, err := repo.FindRequestByTokenHash(ctx, strings.Repeat("b", 64))
	if err != nil || got == nil || got.ID != req.ID || len(got.InterviewerIDs) != 2 || got.InterviewerIDs[0] != 7 {
		t.Fatalf("トークンから引けない: %+v %v", got, err)
	}
	if none, _ := repo.FindRequestByTokenHash(ctx, strings.Repeat("c", 64)); none != nil {
		t.Fatal("無いトークン")
	}
	list, _ := repo.ListSlots(ctx, req.ID)
	if len(list) != 1 {
		t.Fatalf("候補: %+v", list)
	}
	if latest, _ := repo.LatestRequest(ctx, 100); latest.ID != req.ID {
		t.Fatal("最新の依頼が違う")
	}

	ok, err := repo.MarkConfirmed(ctx, req.ID, list[0].ID, 55, "ev-1", now)
	if err != nil || !ok {
		t.Fatalf("確定: %v %v", ok, err)
	}
	if ok, _ := repo.MarkConfirmed(ctx, req.ID, list[0].ID, 55, "ev-2", now); ok {
		t.Fatal("確定済みはもう確定できない")
	}
	if ok, _ := repo.MarkConfirmed(ctx, old.ID, slots[0].ID, 55, "ev-3", now); ok {
		t.Fatal("取り消した依頼は確定できない")
	}
	got, _ = repo.FindRequest(ctx, req.ID)
	if got.Status != models.SchedulingStatusConfirmed || *got.CalendarEventID != "ev-1" || *got.SelectionInterviewID != 55 {
		t.Fatalf("確定の内容: %+v", got)
	}
}

func TestSchedulingMySQL_同じ面接官の確定は1件ずつ(t *testing.T) {
	repo := newSchedulingMySQLRepo(t)
	ctx := context.Background()
	now := time.Now()
	for _, id := range []uint{7, 8} {
		if err := repo.db.Exec("INSERT INTO calendar_connections (company_user_id, provider, scopes, created_at, updated_at) VALUES (?, 'google', '', ?, ?)", id, now, now).Error; err != nil {
			t.Fatal(err)
		}
	}
	var inside, maxInside atomic.Int32
	var wg sync.WaitGroup
	for _, ids := range [][]uint{{7, 8}, {8, 7}, {8}, {7, 8}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := repo.WithInterviewerLock(ctx, ids, func() error {
				n := inside.Add(1)
				for {
					m := maxInside.Load()
					if n <= m || maxInside.CompareAndSwap(m, n) {
						break
					}
				}
				time.Sleep(50 * time.Millisecond)
				inside.Add(-1)
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if maxInside.Load() != 1 {
		t.Fatalf("同じ面接官の確定が同時に %d 件走った", maxInside.Load())
	}
}

func TestSchedulingMySQL_時間帯の保存(t *testing.T) {
	repo := newSchedulingMySQLRepo(t)
	ctx := context.Background()
	if s, err := repo.Settings(ctx, 1); err != nil || s != nil {
		t.Fatalf("未設定は nil: %+v %v", s, err)
	}
	for _, end := range []int{1080, 1020} {
		if err := repo.SaveSettings(ctx, &models.CompanySchedulingSetting{CompanyID: 1, Weekdays: "1,2", StartMinute: 540, EndMinute: end, TimeZone: "Asia/Tokyo", UpdatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if s, _ := repo.Settings(ctx, 1); s.EndMinute != 1020 || s.Weekdays != "1,2" {
		t.Fatalf("上書きできていない: %+v", s)
	}
}

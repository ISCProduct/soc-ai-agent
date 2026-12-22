package repositories

import (
	"context"
	"errors"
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

	stale := now.Add(-5 * time.Minute)
	if err := repo.ClaimSlot(ctx, req.ID, req.InterviewerIDs, list[0], now, stale); err != nil {
		t.Fatalf("押さえ: %v", err)
	}
	// 押さえた依頼は、同じ応募で作り直しても取り消さない
	if err := repo.CreateRequest(ctx, newRequest(100, strings.Repeat("e", 64), now), []models.SchedulingSlot{{StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.FindRequest(ctx, req.ID); got.Status != models.SchedulingStatusConfirming {
		t.Fatalf("処理中が取り消された: %s", got.Status)
	}
	if err := repo.ClaimSlot(ctx, req.ID, req.InterviewerIDs, list[0], now, stale); !errors.Is(err, ErrSchedulingNotOpen) {
		t.Fatalf("処理中はもう押さえられない: %v", err)
	}
	if err := repo.ClaimSlot(ctx, old.ID, old.InterviewerIDs, slots[0], now, stale); !errors.Is(err, ErrSchedulingNotOpen) {
		t.Fatalf("取り消した依頼は押さえられない: %v", err)
	}
	ok, err := repo.FinishConfirm(ctx, req.ID, 55, "ev-1", now)
	if err != nil || !ok {
		t.Fatalf("確定: %v %v", ok, err)
	}
	if ok, _ := repo.FinishConfirm(ctx, req.ID, 55, "ev-2", now); ok {
		t.Fatal("確定済みはもう確定できない")
	}
	got, _ = repo.FindRequest(ctx, req.ID)
	if got.Status != models.SchedulingStatusConfirmed || *got.CalendarEventID != "ev-1" || *got.SelectionInterviewID != 55 || *got.ConfirmedSlotID != list[0].ID {
		t.Fatalf("確定の内容: %+v", got)
	}
}

func TestSchedulingMySQL_同じ面接官の重なる枠は1件しか押さえられない(t *testing.T) {
	repo := newSchedulingMySQLRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, id := range []uint{7, 8} {
		if err := repo.db.Exec("INSERT INTO calendar_connections (company_user_id, provider, scopes, created_at, updated_at) VALUES (?, 'google', '', ?, ?)", id, now, now).Error; err != nil {
			t.Fatal(err)
		}
	}
	// 面接官の組み合わせが違う依頼を 8 件。どれも面接官 8 を含み、時間が重なる。
	type claim struct {
		req  *models.SchedulingRequest
		slot models.SchedulingSlot
	}
	var claims []claim
	for i := range 8 {
		req := newRequest(uint(100+i%2), strings.Repeat(string(rune('a'+i)), 64), now)
		req.InterviewerIDs = [][]uint{{7, 8}, {8}, {8, 7}}[i%3]
		start := now.Add(time.Duration(60+i*5) * time.Minute) // 5分ずつずらす（1時間の枠なので全部重なる）
		sl := []models.SchedulingSlot{{StartAt: start, EndAt: start.Add(time.Hour)}}
		if err := repo.db.Create(req).Error; err != nil {
			t.Fatal(err)
		}
		sl[0].RequestID = req.ID
		if err := repo.db.Create(&sl).Error; err != nil {
			t.Fatal(err)
		}
		claims = append(claims, claim{req, sl[0]})
	}
	var wg sync.WaitGroup
	var won, booked atomic.Int32
	for _, c := range claims {
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch err := repo.ClaimSlot(ctx, c.req.ID, c.req.InterviewerIDs, c.slot, now, now.Add(-5*time.Minute)); {
			case err == nil:
				won.Add(1)
			case errors.Is(err, ErrSchedulingSlotBooked):
				booked.Add(1)
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if won.Load() != 1 || booked.Load() != 7 {
		t.Fatalf("押さえられたのは %d 件（1件のはず）、重なりで弾いたのは %d 件", won.Load(), booked.Load())
	}

	// 面接官が重ならなければ同じ時間でも押さえられる
	other := newRequest(101, strings.Repeat("z", 64), now)
	other.InterviewerIDs = []uint{9}
	if err := repo.db.Exec("INSERT INTO company_users (id) VALUES (9)").Error; err != nil {
		t.Fatal(err)
	}
	sl := []models.SchedulingSlot{{StartAt: claims[0].slot.StartAt, EndAt: claims[0].slot.EndAt}}
	if err := repo.CreateRequest(ctx, other, sl); err != nil {
		t.Fatal(err)
	}
	if err := repo.ClaimSlot(ctx, other.ID, other.InterviewerIDs, sl[0], now, now.Add(-5*time.Minute)); err != nil {
		t.Fatalf("面接官が違えば押さえられる: %v", err)
	}
	// 外した押さえは重なりに数えない
	if err := repo.ReleaseClaim(ctx, other.ID, now); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.FindRequest(ctx, other.ID); got.Status != models.SchedulingStatusOpen || got.ConfirmedSlotID != nil {
		t.Fatalf("回答待ちに戻っていない: %+v", got)
	}
}

func TestSchedulingMySQL_止まった押さえは期限が過ぎたら重なりに数えず取り直せる(t *testing.T) {
	repo := newSchedulingMySQLRepo(t)
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Millisecond)
	a, b := newRequest(100, strings.Repeat("a", 64), t0), newRequest(101, strings.Repeat("b", 64), t0)
	slot := func(req *models.SchedulingRequest) models.SchedulingSlot {
		sl := []models.SchedulingSlot{{StartAt: t0.Add(2 * time.Hour), EndAt: t0.Add(3 * time.Hour)}}
		if err := repo.CreateRequest(ctx, req, sl); err != nil {
			t.Fatal(err)
		}
		return sl[0]
	}
	sa, sb := slot(a), slot(b)
	if err := repo.ClaimSlot(ctx, a.ID, a.InterviewerIDs, sa, t0, t0.Add(-5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := repo.ClaimSlot(ctx, b.ID, b.InterviewerIDs, sb, t0, t0.Add(-5*time.Minute)); !errors.Is(err, ErrSchedulingSlotBooked) {
		t.Fatalf("処理中の押さえと重なる: %v", err)
	}
	later := t0.Add(6 * time.Minute)
	if err := repo.ClaimSlot(ctx, b.ID, b.InterviewerIDs, sb, later, later.Add(-5*time.Minute)); err != nil {
		t.Fatalf("止まった押さえは数えない: %v", err)
	}
	if err := repo.ClaimSlot(ctx, a.ID, a.InterviewerIDs, sa, later, later.Add(-5*time.Minute)); !errors.Is(err, ErrSchedulingSlotBooked) {
		t.Fatalf("取り直した b と重なる: %v", err)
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

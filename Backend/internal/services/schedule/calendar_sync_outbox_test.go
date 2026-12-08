package schedule

import (
	"Backend/domain/repository"
	"Backend/internal/config"
	"Backend/internal/crypto"
	"Backend/internal/models"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

// ---- 偽物 ----

type memScheduleRepo struct {
	events map[uint]*models.ScheduleEvent
	nextID uint
	// 以下は *WithCalendarSync / SetGoogleEventID の呼び出し記録
	enqueued []string
	deleted  []string
	setIDs   map[uint]string
}

func (r *memScheduleRepo) Create(event *models.ScheduleEvent) error {
	if r.events == nil {
		r.events = map[uint]*models.ScheduleEvent{}
	}
	r.nextID++
	event.ID = r.nextID
	copied := *event
	r.events[event.ID] = &copied
	return nil
}

func (r *memScheduleRepo) FindByID(id uint) (*models.ScheduleEvent, error) {
	ev, ok := r.events[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	copied := *ev
	return &copied, nil
}

func (r *memScheduleRepo) Update(event *models.ScheduleEvent) error {
	copied := *event
	r.events[event.ID] = &copied
	return nil
}

func (r *memScheduleRepo) Delete(id uint) error {
	delete(r.events, id)
	return nil
}

func (r *memScheduleRepo) ListByUser(uint) ([]models.ScheduleEvent, error) { return nil, nil }
func (r *memScheduleRepo) ListByUserAndRange(uint, time.Time, time.Time) ([]models.ScheduleEvent, error) {
	return nil, nil
}

func (r *memScheduleRepo) CreateWithCalendarSync(_ context.Context, ev *models.ScheduleEvent, eventID string) error {
	r.enqueued = append(r.enqueued, eventID)
	return r.Create(ev)
}

func (r *memScheduleRepo) UpdateWithCalendarSync(_ context.Context, ev *models.ScheduleEvent, eventID string) error {
	r.enqueued = append(r.enqueued, eventID)
	return r.Update(ev)
}

func (r *memScheduleRepo) DeleteWithCalendarSync(_ context.Context, id, _ uint, googleEventID string) error {
	r.deleted = append(r.deleted, googleEventID)
	return r.Delete(id)
}

func (r *memScheduleRepo) UpdateGoogleCalendarEventID(ctx context.Context, id uint, googleEventID string) error {
	return r.SetGoogleEventID(ctx, id, googleEventID)
}

func (r *memScheduleRepo) SetGoogleEventID(_ context.Context, id uint, googleEventID string) error {
	if r.setIDs == nil {
		r.setIDs = map[uint]string{}
	}
	r.setIDs[id] = googleEventID
	return nil
}

type fakeTokens struct{ connected bool }

func (f fakeTokens) FindByUserID(uint) (*models.UserGoogleToken, error) {
	if !f.connected {
		return nil, repository.ErrNotFound
	}
	key := config.TokenEncryptionKey()
	if key == "" {
		key = "default-key-change-in-production"
	}
	access, _ := crypto.EncryptToken("test-access", key)
	refresh, _ := crypto.EncryptToken("test-refresh", key)
	return &models.UserGoogleToken{EncryptedAccessToken: access, EncryptedRefreshToken: refresh, Expiry: time.Now().Add(time.Hour), CalendarID: "primary"}, nil
}
func (fakeTokens) Upsert(*models.UserGoogleToken) error { return nil }
func (fakeTokens) DeleteByUserID(uint) error            { return nil }

// fakeJobs は処理結果（Done / Retry / Fail）だけを記録する。
type fakeJobs struct {
	result   string
	next     time.Time
	claimFor []models.CalendarSyncJob
}

func (f *fakeJobs) ClaimDue(context.Context, time.Time, int, time.Duration) ([]models.CalendarSyncJob, error) {
	return f.claimFor, nil
}
func (f *fakeJobs) ClaimBySchedule(context.Context, uint, time.Time, time.Duration) (*models.CalendarSyncJob, error) {
	if len(f.claimFor) == 0 {
		return nil, nil
	}
	return &f.claimFor[0], nil
}
func (f *fakeJobs) Done(context.Context, models.CalendarSyncJob) error { f.result = "done"; return nil }
func (f *fakeJobs) Retry(_ context.Context, _ models.CalendarSyncJob, next time.Time, _ string) error {
	f.result, f.next = "retry", next
	return nil
}
func (f *fakeJobs) Fail(context.Context, models.CalendarSyncJob, time.Time, string) error {
	f.result = "fail"
	return nil
}
func (f *fakeJobs) RetryFailedForUser(context.Context, uint, time.Time) error { return nil }
func (f *fakeJobs) PurgeFailed(context.Context, time.Time) error              { return nil }

// fakeGoogle は Google Calendar API の代わり。メソッドとパスごとに返す状態コードを決め、受けた要求を記録する。
type fakeGoogle struct {
	mu       sync.Mutex
	status   map[string]int // "POST /events" → 200 など。無ければ 200
	requests []string
	bodies   []map[string]any
}

func (g *fakeGoogle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	key := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/calendars/primary")
	g.requests = append(g.requests, key)
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	g.bodies = append(g.bodies, body)
	if code, ok := g.status[key]; ok {
		w.WriteHeader(code)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func strPtr(s string) *string { return &s }

// ---- 処理する側 ----

func TestCalendarOutbox_Reconcile(t *testing.T) {
	const jobID = "jobid0000000000000000000a"
	schedule := func(googleID string) map[uint]*models.ScheduleEvent {
		return map[uint]*models.ScheduleEvent{1: {ID: 1, UserID: 9, CompanyName: "テスト株式会社", Stage: "1次面接", ScheduledAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), GoogleCalendarEventID: googleID}}
	}
	tests := []struct {
		name      string
		events    map[uint]*models.ScheduleEvent
		connected bool
		attempts  int
		status    map[string]int
		wantReqs  []string
		wantSetID string
		want      string
	}{
		{"予定あり・未作成 → ID を指定して作成", schedule(""), true, 0, nil, []string{"POST /events"}, jobID, "done"},
		{"作成が 409（作成済み） → 更新して成功", schedule(""), true, 0, map[string]int{"POST /events": 409}, []string{"POST /events", "PUT /events/" + jobID}, jobID, "done"},
		{"予定あり・作成済み → 更新だけ", schedule("g1"), true, 0, nil, []string{"PUT /events/g1"}, "", "done"},
		{"更新が 404（カレンダーで消された） → 作り直す", schedule("g1"), true, 0, map[string]int{"PUT /events/g1": 404}, []string{"PUT /events/g1", "POST /events"}, jobID, "done"},
		{"予定が消えた → 削除。404 も成功", nil, true, 0, map[string]int{"DELETE /events/" + jobID: 404}, []string{"DELETE /events/" + jobID}, "", "done"},
		{"503 → やり直し", schedule(""), true, 0, map[string]int{"POST /events": 503}, []string{"POST /events"}, "", "retry"},
		{"503 が上限回数 → あきらめる", schedule(""), true, calendarJobMaxTries - 1, map[string]int{"POST /events": 503}, []string{"POST /events"}, "", "fail"},
		{"400 → 直らないのであきらめる", schedule(""), true, 0, map[string]int{"POST /events": 400}, []string{"POST /events"}, "", "fail"},
		{"連携が外れている → 捨てる", schedule(""), false, 0, nil, nil, "", "done"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			google := &fakeGoogle{status: tt.status}
			srv := httptest.NewServer(google)
			defer srv.Close()

			repo := &memScheduleRepo{events: tt.events}
			if repo.events == nil {
				repo.events = map[uint]*models.ScheduleEvent{}
			}
			jobs := &fakeJobs{}
			svc := &CalendarSyncService{tokenRepo: fakeTokens{connected: tt.connected}, scheduleRepo: repo, oauthConfig: &oauth2.Config{}, apiBase: srv.URL}
			svc.SetOutbox(jobs, repo)

			svc.runJob(context.Background(), models.CalendarSyncJob{ID: 5, ScheduleID: 1, UserID: 9, GoogleEventID: strPtr(jobID), Revision: 1, Attempts: tt.attempts})

			if jobs.result != tt.want {
				t.Fatalf("結果 = %q, want %q（要求: %v）", jobs.result, tt.want, google.requests)
			}
			if strings.Join(google.requests, ",") != strings.Join(tt.wantReqs, ",") {
				t.Fatalf("要求 = %v, want %v", google.requests, tt.wantReqs)
			}
			if got := repo.setIDs[1]; got != tt.wantSetID {
				t.Fatalf("予定に書いた ID = %q, want %q", got, tt.wantSetID)
			}
			if len(google.requests) > 0 && google.requests[0] == "POST /events" && google.bodies[0]["id"] != jobID {
				t.Fatalf("作成時に ID を指定していない: %v", google.bodies[0])
			}
			if tt.want == "retry" && time.Until(jobs.next) < 50*time.Second {
				t.Fatalf("1回目の失敗後の待ちが短い: %s", time.Until(jobs.next))
			}
		})
	}
}

func TestNewCalendarEventID_IsValidForGoogle(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-v]{26}$`)
	seen := map[string]bool{}
	for range 100 {
		id := NewCalendarEventID()
		if !re.MatchString(id) {
			t.Fatalf("Google が受け付けない ID: %q", id)
		}
		if seen[id] {
			t.Fatalf("ID が重複した: %q", id)
		}
		seen[id] = true
	}
}

// ---- 予定サービス ----

type recordingSyncer struct {
	connected bool
	synced    chan uint
}

func (r *recordingSyncer) ShouldSync(uint) bool { return r.connected }
func (r *recordingSyncer) SyncNow(id uint)      { r.synced <- id }

func TestScheduleService_EnqueuesCalendarSyncOnlyWhenConnected(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for _, connected := range []bool{true, false} {
		repo := &memScheduleRepo{}
		syncer := &recordingSyncer{connected: connected, synced: make(chan uint, 3)}
		svc := NewScheduleService(repo)
		svc.SetCalendarSyncService(syncer)

		ev, err := svc.Create(9, "テスト株式会社", "1次面接", "", at, "")
		if err != nil {
			t.Fatal(err)
		}
		repo.events[ev.ID].GoogleCalendarEventID = "g1"
		if _, err := svc.Update(9, ev.ID, "テスト株式会社", "2次面接", nil, at, nil); err != nil {
			t.Fatal(err)
		}
		if err := svc.Delete(9, ev.ID); err != nil {
			t.Fatal(err)
		}

		if !connected {
			if len(repo.enqueued)+len(repo.deleted) != 0 {
				t.Fatalf("連携していないのに送信待ちを作った: %v %v", repo.enqueued, repo.deleted)
			}
			continue
		}
		if len(repo.enqueued) != 2 || !regexp.MustCompile(`^[0-9a-v]{26}$`).MatchString(repo.enqueued[0]) {
			t.Fatalf("作成・更新で送信待ちを作っていない: %v", repo.enqueued)
		}
		if len(repo.deleted) != 1 || repo.deleted[0] != "g1" {
			t.Fatalf("削除で保存済みの Google の ID を渡していない: %v", repo.deleted)
		}
		for range 3 {
			select {
			case <-syncer.synced:
			case <-time.After(2 * time.Second):
				t.Fatal("保存のあとすぐ同期を始めていない")
			}
		}
	}
}

func TestCalendarStatusErrorIsRetryableOnlyForTransientHTTP(t *testing.T) {
	if !isRetryableCalendar(calendarStatusError(503)) || !isRetryableCalendar(calendarStatusError(429)) {
		t.Fatal("503 と 429 は再試行する")
	}
	if isRetryableCalendar(calendarStatusError(400)) || isRetryableCalendar(calendarStatusError(404)) {
		t.Fatal("4xx（429以外）は再試行しない")
	}
	if isRetryableCalendar(errors.New("x")) {
		t.Fatal("ただのエラーは再試行しない")
	}
}

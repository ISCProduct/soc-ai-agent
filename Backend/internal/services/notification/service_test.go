package notification

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"Backend/internal/models"
)

// #2033: アプリ内通知。

// memStore は Store のメモリ実装。dedupe_key の一意制約と user_id の絞り込みを本物と同じにする。
type memStore struct {
	rows     []models.Notification
	events   []models.ScheduleEvent
	settings map[uint]models.NotificationSetting
	emails   map[uint]memEmail
	fail     error
}

type memEmail struct {
	addr     string
	verified bool
}

func (m *memStore) Create(n *models.Notification) (bool, error) {
	if m.fail != nil {
		return false, m.fail
	}
	if n.DedupeKey != nil {
		for _, r := range m.rows {
			if r.UserID == n.UserID && r.DedupeKey != nil && *r.DedupeKey == *n.DedupeKey {
				return false, nil
			}
		}
	}
	n.ID = uint(len(m.rows) + 1)
	m.rows = append(m.rows, *n)
	return true, nil
}

func (m *memStore) NotificationSettings(_ context.Context, userID uint) (models.NotificationSetting, error) {
	if s, ok := m.settings[userID]; ok {
		return s, nil
	}
	return models.DefaultNotificationSetting(userID), nil
}

func (m *memStore) SaveNotificationSettings(_ context.Context, s *models.NotificationSetting) error {
	if m.fail != nil {
		return m.fail
	}
	if m.settings == nil {
		m.settings = map[uint]models.NotificationSetting{}
	}
	m.settings[s.UserID] = *s
	return nil
}

func (m *memStore) ReminderEmail(_ context.Context, userID uint) (string, bool, error) {
	e := m.emails[userID]
	return e.addr, e.verified, nil
}

// memMailer は送ったメールを記録する。送信は別の goroutine から呼ばれるので、記録は mu で守る。
// block を閉じるまで送信を戻さないようにもできる（応答しないメールサーバーの代わり）。
type memMailer struct {
	mu       sync.Mutex
	sent     []sentMail
	fail     error
	block    chan struct{}
	canceled int // 期限で止めた送信の数
}

type sentMail struct{ to, heading, when, link string }

func (m *memMailer) SendScheduleReminderEmailContext(ctx context.Context, to, heading, when, link string) error {
	m.mu.Lock()
	m.sent = append(m.sent, sentMail{to, heading, when, link})
	m.mu.Unlock()
	if m.block != nil {
		// 応答しないメールサーバー。期限が来たら送信を止めて戻る（本物の送信と同じ）
		select {
		case <-m.block:
		case <-ctx.Done():
			m.mu.Lock()
			m.canceled++
			m.mu.Unlock()
			return ctx.Err()
		}
	}
	return m.fail
}

func (m *memMailer) sentCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

func (m *memStore) ListForUser(userID uint, limit int, beforeID uint) ([]models.Notification, error) {
	var out []models.Notification
	for i := len(m.rows) - 1; i >= 0 && len(out) < limit; i-- {
		r := m.rows[i]
		if r.UserID == userID && (beforeID == 0 || r.ID < beforeID) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memStore) ListUnreadForUser(userID uint, limit int, excludeKinds []string) ([]models.Notification, error) {
	var out []models.Notification
	for i := len(m.rows) - 1; i >= 0 && len(out) < limit; i-- {
		r := m.rows[i]
		if r.UserID != userID || r.ReadAt != nil {
			continue
		}
		skip := false
		for _, k := range excludeKinds {
			if r.Kind == k {
				skip = true
			}
		}
		if !skip {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memStore) UnreadCount(userID uint) (int64, error) {
	var n int64
	for _, r := range m.rows {
		if r.UserID == userID && r.ReadAt == nil {
			n++
		}
	}
	return n, nil
}

func (m *memStore) MarkRead(userID, id uint, at time.Time) (int64, error) {
	for i := range m.rows {
		if m.rows[i].ID == id && m.rows[i].UserID == userID && m.rows[i].ReadAt == nil {
			m.rows[i].ReadAt = &at
			return 1, nil
		}
	}
	return 0, nil
}

func (m *memStore) MarkAllRead(userID uint, at time.Time) error {
	for i := range m.rows {
		if m.rows[i].UserID == userID && m.rows[i].ReadAt == nil {
			m.rows[i].ReadAt = &at
		}
	}
	return nil
}

func (m *memStore) ScheduleEventsBetween(from, to time.Time) ([]models.ScheduleEvent, error) {
	var out []models.ScheduleEvent
	for _, e := range m.events {
		if !e.ScheduledAt.Before(from) && e.ScheduledAt.Before(to) {
			out = append(out, e)
		}
	}
	return out, nil
}

func TestNotify(t *testing.T) {
	store := &memStore{}
	s := NewService(store)

	s.Notify(Notice{UserID: 1, Kind: models.NotificationKindScout, Title: strings.Repeat("あ", 250), DedupeKey: "scout:1"})
	s.Notify(Notice{UserID: 1, Kind: models.NotificationKindScout, Title: "同じスカウト", DedupeKey: "scout:1"}) // 二重通知しない
	s.Notify(Notice{UserID: 0, Kind: "x", Title: "宛先なし"})                                                  // 作らない
	s.Notify(Notice{UserID: 1, Kind: "x", Title: "  "})                                                    // 見出しなしは作らない

	if len(store.rows) != 1 {
		t.Fatalf("件数 = %d, want 1", len(store.rows))
	}
	if got := len([]rune(store.rows[0].Title)); got != maxTitleRunes {
		t.Fatalf("見出しの長さ = %d, want %d（切り詰める）", got, maxTitleRunes)
	}

	// 保存に失敗しても呼び出し元を止めない（panic しない・エラーを返さない）
	NewService(&memStore{fail: errors.New("db down")}).Notify(Notice{UserID: 1, Kind: "x", Title: "t"})
	var nilSvc *Service
	nilSvc.Notify(Notice{UserID: 1, Kind: "x", Title: "t"})
}

func TestMarkRead_本人の通知だけ(t *testing.T) {
	store := &memStore{}
	s := NewService(store)
	s.Notify(Notice{UserID: 1, Kind: "x", Title: "本人"})
	s.Notify(Notice{UserID: 2, Kind: "x", Title: "他人"})

	if err := s.MarkRead(1, 2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("他人の通知を既読にできた: err = %v", err)
	}
	if err := s.MarkRead(1, 1); err != nil {
		t.Fatalf("本人の通知: %v", err)
	}
	if err := s.MarkRead(1, 1); err != nil {
		t.Fatalf("既読済みをもう一度既読にしても成功（冪等）: %v", err)
	}
	if n, _ := s.UnreadCount(1); n != 0 {
		t.Fatalf("未読 = %d", n)
	}
	if n, _ := s.UnreadCount(2); n != 1 {
		t.Fatalf("他人の未読が変わった: %d", n)
	}
	if err := s.MarkRead(1, 99); !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しない通知: %v", err)
	}
}

func TestNotifyUpcomingSchedules(t *testing.T) {
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, jst)
	store := &memStore{events: []models.ScheduleEvent{
		{ID: 1, UserID: 5, Title: "A社 ES締切", ScheduledAt: now.Add(5 * time.Hour)},
		{ID: 2, UserID: 5, Title: "B社 面接", ScheduledAt: now.Add(30 * time.Hour)}, // 24時間より先は出さない
	}}
	s := NewService(store)
	s.now = func() time.Time { return now }

	s.NotifyUpcomingSchedules()
	s.NotifyUpcomingSchedules() // 定期処理が何度走っても1件
	if len(store.rows) != 1 {
		t.Fatalf("件数 = %d, want 1", len(store.rows))
	}
	r := store.rows[0]
	if r.UserID != 5 || r.Kind != models.NotificationKindDeadline || !strings.Contains(r.Title, "A社 ES締切") || r.Link != "/schedule" {
		t.Fatalf("通知 = %+v", r)
	}

	// 予定の日時を変えたら、改めて知らせる
	store.events[0].ScheduledAt = now.Add(6 * time.Hour)
	s.NotifyUpcomingSchedules()
	if len(store.rows) != 2 {
		t.Fatalf("日時を変えた予定の件数 = %d, want 2", len(store.rows))
	}
}

// SOCAIAGENT-603: 前日（明日の予定）と当日の朝（今日の予定）の境目を JST で確かめる。
func TestNotifyUpcomingSchedules_前日と当日の境目(t *testing.T) {
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, jst) }
	cases := []struct {
		name    string
		now     time.Time
		event   time.Time
		wantKey string // 空なら出さない
		title   string
	}{
		{"当日 6:59 はまだ出さない", at(10, 6, 59), at(10, 15, 0), "", ""},
		{"当日 7:00 から今日の予定", at(10, 7, 0), at(10, 15, 0), "schedule-day:", "今日の予定: "},
		{"当日でも予定の時刻を過ぎたら出さない（取得範囲の外）", at(10, 16, 0), at(10, 15, 0), "", ""},
		{"前日 23:59 は明日の予定", at(9, 23, 59), at(10, 9, 0), "schedule:", "明日の予定: "},
		{"0:00 になったら今日（7時前なので出さない）", at(10, 0, 0), at(10, 9, 0), "", ""},
		{"前日 0:00 の深夜の予定は明日（UTC では前日）", at(9, 8, 0), at(10, 0, 30), "schedule:", "明日の予定: "},
		{"明後日の予定は24時間以内でも出さない", at(9, 23, 0), at(11, 0, 30), "", ""},
		// 定期処理は起動した時刻を基準に毎時動く（例：毎時20分）。23時台の回で明日の残りの予定も拾う
		{"23:20 の回で、明日 23:50 の予定（24時間より先）も前日の通知を出す", at(9, 23, 20), at(10, 23, 50), "schedule:", "明日の予定: "},
		{"22:20 の回では、明日 23:50 の予定はまだ出さない（23時台の回で出す）", at(9, 22, 20), at(10, 23, 50), "", ""},
		{"0:20 の回では、明日 23:50 の予定は出さない（夜中に前日の通知を出さない）", at(9, 0, 20), at(10, 23, 50), "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store := &memStore{events: []models.ScheduleEvent{{ID: 7, UserID: 5, Title: "C社 面接", ScheduledAt: c.event.UTC()}}}
			s := NewService(store)
			s.now = func() time.Time { return c.now.UTC() }
			s.NotifyUpcomingSchedules()
			if c.wantKey == "" {
				if len(store.rows) != 0 {
					t.Fatalf("出さないはずが %+v", store.rows)
				}
				return
			}
			if len(store.rows) != 1 {
				t.Fatalf("件数 = %d, want 1", len(store.rows))
			}
			r := store.rows[0]
			wantKey := fmt.Sprintf("%s7:%d", c.wantKey, c.event.Unix())
			if r.DedupeKey == nil || *r.DedupeKey != wantKey || !strings.HasPrefix(r.Title, c.title) {
				t.Fatalf("通知 = key %v title %q, want key %q title %q…", r.DedupeKey, r.Title, wantKey, c.title)
			}
		})
	}
}

// 前日に知らせた予定も、当日の朝にもう1件知らせる（種類ごとに1件）。
func TestNotifyUpcomingSchedules_前日と当日で2件(t *testing.T) {
	event := time.Date(2026, 12, 10, 15, 0, 0, 0, jst)
	store := &memStore{events: []models.ScheduleEvent{{ID: 3, UserID: 5, Title: "D社 説明会", ScheduledAt: event}}}
	s := NewService(store)
	now := time.Date(2026, 12, 9, 20, 0, 0, 0, jst)
	s.now = func() time.Time { return now }
	s.NotifyUpcomingSchedules()
	now = time.Date(2026, 12, 10, 7, 0, 0, 0, jst)
	s.NotifyUpcomingSchedules()
	s.NotifyUpcomingSchedules()
	if len(store.rows) != 2 {
		t.Fatalf("件数 = %d, want 2（前日と当日の朝）", len(store.rows))
	}
}

func TestNotifyUpcomingSchedules_設定でオフ(t *testing.T) {
	now := time.Date(2026, 12, 9, 20, 0, 0, 0, jst)
	events := []models.ScheduleEvent{
		{ID: 1, UserID: 5, Title: "今日", ScheduledAt: time.Date(2026, 12, 9, 22, 0, 0, 0, jst)},
		{ID: 2, UserID: 5, Title: "明日", ScheduledAt: time.Date(2026, 12, 10, 9, 0, 0, 0, jst)},
	}
	cases := []struct {
		name               string
		dayBefore, sameDay bool
		want               []string
	}{
		{"両方オン", true, true, []string{"今日の予定: 今日", "明日の予定: 明日"}},
		{"前日だけオフ", false, true, []string{"今日の予定: 今日"}},
		{"当日だけオフ", true, false, []string{"明日の予定: 明日"}},
		{"両方オフ", false, false, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store := &memStore{events: events, settings: map[uint]models.NotificationSetting{
				5: {UserID: 5, ScheduleDayBefore: c.dayBefore, ScheduleSameDay: c.sameDay},
			}}
			s := NewService(store)
			s.now = func() time.Time { return now }
			s.NotifyUpcomingSchedules()
			var got []string
			for _, r := range store.rows {
				got = append(got, r.Title)
			}
			if strings.Join(got, ",") != strings.Join(c.want, ",") {
				t.Fatalf("通知 = %v, want %v", got, c.want)
			}
		})
	}
}

func TestNotifyUpcomingSchedules_メール(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, jst)
	event := time.Date(2026, 12, 10, 15, 30, 0, 0, jst)
	newStore := func(email bool, verified bool) *memStore {
		return &memStore{
			events:   []models.ScheduleEvent{{ID: 9, UserID: 5, Title: "E社 面接", Notes: "社外秘のメモ", ScheduledAt: event}},
			settings: map[uint]models.NotificationSetting{5: {UserID: 5, ScheduleDayBefore: true, ScheduleSameDay: true, ScheduleEmail: email}},
			emails:   map[uint]memEmail{5: {addr: "student@example.com", verified: verified}},
		}
	}

	t.Run("オンで認証済みなら、新しく作れたときだけ1通", func(t *testing.T) {
		store := newStore(true, true)
		mailer := &memMailer{}
		s := NewService(store)
		s.SetReminderMailer(mailer, "https://app.example.com/")
		s.now = func() time.Time { return now }
		s.NotifyUpcomingSchedules()
		s.NotifyUpcomingSchedules() // 2回目は通知が作り済みなので送らない
		if len(mailer.sent) != 1 {
			t.Fatalf("送信数 = %d, want 1", len(mailer.sent))
		}
		m := mailer.sent[0]
		if m.to != "student@example.com" || m.heading != "今日の予定: E社 面接" || m.when != "2026年12月10日 15:30" || m.link != "https://app.example.com/schedule" {
			t.Fatalf("メール = %+v", m)
		}
		if strings.Contains(m.heading+m.when+m.link, "社外秘") {
			t.Fatalf("メモを載せている: %+v", m)
		}
	})
	t.Run("設定がオフなら送らない", func(t *testing.T) {
		mailer := &memMailer{}
		s := NewService(newStore(false, true))
		s.SetReminderMailer(mailer, "https://app.example.com")
		s.now = func() time.Time { return now }
		s.NotifyUpcomingSchedules()
		if len(mailer.sent) != 0 {
			t.Fatalf("送信数 = %d, want 0", len(mailer.sent))
		}
	})
	t.Run("メール未認証なら送らない（アプリ内の通知は作る）", func(t *testing.T) {
		store := newStore(true, false)
		mailer := &memMailer{}
		s := NewService(store)
		s.SetReminderMailer(mailer, "https://app.example.com")
		s.now = func() time.Time { return now }
		s.NotifyUpcomingSchedules()
		if len(mailer.sent) != 0 || len(store.rows) != 1 {
			t.Fatalf("送信数 = %d・通知 = %d, want 0・1", len(mailer.sent), len(store.rows))
		}
	})
	t.Run("送信に失敗しても通知は作り、次の回に再送しない", func(t *testing.T) {
		store := newStore(true, true)
		mailer := &memMailer{fail: errors.New("smtp down")}
		s := NewService(store)
		s.SetReminderMailer(mailer, "https://app.example.com")
		s.now = func() time.Time { return now }
		s.NotifyUpcomingSchedules()
		s.NotifyUpcomingSchedules()
		if len(mailer.sent) != 1 || len(store.rows) != 1 {
			t.Fatalf("送信数 = %d・通知 = %d, want 1・1", len(mailer.sent), len(store.rows))
		}
	})
	t.Run("メールの送り先を設定していなければ送らない", func(t *testing.T) {
		store := newStore(true, true)
		s := NewService(store)
		s.now = func() time.Time { return now }
		s.NotifyUpcomingSchedules()
		if len(store.rows) != 1 {
			t.Fatalf("通知 = %d, want 1", len(store.rows))
		}
	})
}

func TestSaveNotificationSettings(t *testing.T) {
	store := &memStore{}
	s := NewService(store)
	got, err := s.NotificationSettings(context.Background(), 5)
	if err != nil || !got.ScheduleDayBefore || !got.ScheduleSameDay || got.ScheduleEmail {
		t.Fatalf("初期値 = %+v, %v（前日・当日オン、メールオフ）", got, err)
	}
	saved, err := s.SaveNotificationSettings(context.Background(), 5, false, true, true)
	if err != nil || saved.UserID != 5 || saved.ScheduleDayBefore || !saved.ScheduleSameDay || !saved.ScheduleEmail || saved.UpdatedAt.IsZero() {
		t.Fatalf("保存 = %+v, %v", saved, err)
	}
	if got, _ := s.NotificationSettings(context.Background(), 5); got != saved {
		t.Fatalf("読み直し = %+v, want %+v", got, saved)
	}
	if _, err := NewService(&memStore{fail: errors.New("db down")}).SaveNotificationSettings(context.Background(), 5, true, true, true); err == nil {
		t.Fatal("保存の失敗を返していない")
	}
}

func TestApplicationStatusNotice(t *testing.T) {
	n, ok := ApplicationStatusNotice(3, 10, "offered", "サンプル株式会社")
	if !ok || n.UserID != 3 || n.Kind != models.NotificationKindApplication || n.DedupeKey != "application:10:offered" ||
		!strings.Contains(n.Body, "サンプル株式会社") {
		t.Fatalf("notice = %+v ok=%v", n, ok)
	}
	for _, st := range []string{"applied", "withdrawn", "accepted", "not_applied"} {
		if _, ok := ApplicationStatusNotice(3, 10, st, ""); ok {
			t.Fatalf("%s は学生自身の操作なので知らせない", st)
		}
	}
}

// 予定のタイトルは任意入力。空なら会社名と選考段階で補い、同じ日の予定を区別できるようにする。
func TestScheduleLabel(t *testing.T) {
	tests := []struct {
		ev   models.ScheduleEvent
		want string
	}{
		{models.ScheduleEvent{Title: " A社 説明会 ", CompanyName: "A社"}, "A社 説明会"},
		{models.ScheduleEvent{CompanyName: "B社", Stage: models.StageFirst}, "B社 1次面接"},
		{models.ScheduleEvent{CompanyName: "C社"}, "C社"},
		{models.ScheduleEvent{}, "予定"},
	}
	for _, tt := range tests {
		if got := scheduleLabel(tt.ev); got != tt.want {
			t.Errorf("scheduleLabel(%+v) = %q, want %q", tt.ev, got, tt.want)
		}
	}
}

// ホームのお知らせ用に、未読だけを（種類を除いて）取れる。新しい既読が多くても、古い未読を取りこぼさない。
func TestListUnread(t *testing.T) {
	store := &memStore{}
	s := NewService(store)
	s.Notify(Notice{UserID: 1, Kind: models.NotificationKindApplication, Title: "古い未読の選考結果"})
	for i := 0; i < 12; i++ {
		s.Notify(Notice{UserID: 1, Kind: models.NotificationKindGuidance, Title: "先生の案内"})
	}
	_ = s.MarkAllRead(2)
	got, err := s.ListUnread(1, 10, []string{models.NotificationKindGuidance})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if len(got) != 1 || got[0].Title != "古い未読の選考結果" {
		t.Fatalf("未読 = %+v", got)
	}
}

// メールの送信が戻らなくても、後ろの学生のアプリ内通知は作り終え、メールは1通ごとの上限で見切って進む（#3064 のレビュー）。
func TestNotifyUpcomingSchedules_メールの送信が戻らなくても進む(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, jst)
	store := &memStore{
		events: []models.ScheduleEvent{
			{ID: 1, UserID: 5, Title: "A社", ScheduledAt: time.Date(2026, 12, 10, 10, 0, 0, 0, jst)},
			{ID: 2, UserID: 6, Title: "B社", ScheduledAt: time.Date(2026, 12, 10, 11, 0, 0, 0, jst)},
		},
		settings: map[uint]models.NotificationSetting{
			5: {UserID: 5, ScheduleDayBefore: true, ScheduleSameDay: true, ScheduleEmail: true},
			6: {UserID: 6, ScheduleDayBefore: true, ScheduleSameDay: true, ScheduleEmail: true},
		},
		emails: map[uint]memEmail{5: {addr: "a@example.com", verified: true}, 6: {addr: "b@example.com", verified: true}},
	}
	block := make(chan struct{})
	defer close(block)
	mailer := &memMailer{block: block}
	s := NewService(store)
	s.SetReminderMailer(mailer, "https://app.example.com")
	s.now = func() time.Time { return now }
	s.emailTimeout = 20 * time.Millisecond

	done := make(chan struct{})
	go func() { s.NotifyUpcomingSchedules(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("メールの送信が戻らないと、定期処理が終わらない")
	}
	if len(store.rows) != 2 {
		t.Fatalf("通知 = %d, want 2（メールより先に全員分を作る）", len(store.rows))
	}
	if got := mailer.sentCount(); got != 2 {
		t.Fatalf("送信を試みた数 = %d, want 2（1通目で止まらない）", got)
	}
	// 待つのをやめるだけでなく、送信そのものを期限で止めている（戻らない送信を残さない）
	mailer.mu.Lock()
	canceled := mailer.canceled
	mailer.mu.Unlock()
	if canceled != 2 {
		t.Errorf("期限で止めた送信 = %d, want 2", canceled)
	}
}

func TestNotifyUpcomingSchedules_メールの送信時間の上限を過ぎたら残りを送らない(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, jst)
	store := &memStore{
		events: []models.ScheduleEvent{
			{ID: 1, UserID: 5, Title: "A社", ScheduledAt: time.Date(2026, 12, 10, 10, 0, 0, 0, jst)},
			{ID: 2, UserID: 6, Title: "B社", ScheduledAt: time.Date(2026, 12, 10, 11, 0, 0, 0, jst)},
		},
		settings: map[uint]models.NotificationSetting{
			5: {UserID: 5, ScheduleSameDay: true, ScheduleEmail: true},
			6: {UserID: 6, ScheduleSameDay: true, ScheduleEmail: true},
		},
		emails: map[uint]memEmail{5: {addr: "a@example.com", verified: true}, 6: {addr: "b@example.com", verified: true}},
	}
	block := make(chan struct{})
	defer close(block)
	mailer := &memMailer{block: block}
	s := NewService(store)
	s.SetReminderMailer(mailer, "https://app.example.com")
	s.now = func() time.Time { return now }
	s.emailTimeout = 50 * time.Millisecond
	s.emailBudget = 10 * time.Millisecond

	s.NotifyUpcomingSchedules()
	if len(store.rows) != 2 {
		t.Fatalf("通知 = %d, want 2", len(store.rows))
	}
	if got := mailer.sentCount(); got != 1 {
		t.Fatalf("送信を試みた数 = %d, want 1（上限を過ぎた残りは送らない）", got)
	}
}

// 送信のエラーの文に宛先が含まれても、ログにはメールアドレスを出さない。
func TestNotifyUpcomingSchedules_送信失敗のログに宛先を出さない(t *testing.T) {
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)

	now := time.Date(2026, 12, 10, 8, 0, 0, 0, jst)
	store := &memStore{
		events:   []models.ScheduleEvent{{ID: 1, UserID: 5, Title: "A社", ScheduledAt: time.Date(2026, 12, 10, 10, 0, 0, 0, jst)}},
		settings: map[uint]models.NotificationSetting{5: {UserID: 5, ScheduleSameDay: true, ScheduleEmail: true}},
		emails:   map[uint]memEmail{5: {addr: "student@example.com", verified: true}},
	}
	mailer := &memMailer{fail: errors.New("550 mailbox unavailable: student@example.com")}
	s := NewService(store)
	s.SetReminderMailer(mailer, "https://app.example.com")
	s.now = func() time.Time { return now }
	s.NotifyUpcomingSchedules()

	out := buf.String()
	if !strings.Contains(out, "予定のメールの送信に失敗") {
		t.Fatalf("失敗のログが無い: %s", out)
	}
	if strings.Contains(out, "student@example.com") {
		t.Fatalf("ログにメールアドレスが出ている: %s", out)
	}
}

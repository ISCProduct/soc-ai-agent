package calendar

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"Backend/internal/crypto"
	"Backend/internal/models"
	"Backend/internal/services/application"
	"Backend/internal/services/notification"
	"Backend/internal/services/shared"
)

// memScheduling は SchedulingStore のフェイク。面接官の押さえは1本の mutex で表す（Repository は行ロック）。
type memScheduling struct {
	mu       sync.Mutex
	lock     sync.Mutex
	settings map[uint]*models.CompanySchedulingSetting
	reqs     []*models.SchedulingRequest
	slots    []models.SchedulingSlot
}

func (m *memScheduling) Settings(_ context.Context, companyID uint) (*models.CompanySchedulingSetting, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.settings[companyID], nil
}

func (m *memScheduling) SaveSettings(_ context.Context, s *models.CompanySchedulingSetting) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.settings == nil {
		m.settings = map[uint]*models.CompanySchedulingSetting{}
	}
	cp := *s
	m.settings[s.CompanyID] = &cp
	return nil
}

func (m *memScheduling) CreateRequest(_ context.Context, req *models.SchedulingRequest, slots []models.SchedulingSlot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.reqs {
		if r.ApplicationID == req.ApplicationID && r.Status == models.SchedulingStatusOpen {
			r.Status = models.SchedulingStatusCancelled
		}
	}
	req.ID = uint(len(m.reqs) + 1)
	cp := *req
	m.reqs = append(m.reqs, &cp)
	for i := range slots {
		slots[i].ID = uint(len(m.slots) + 1)
		slots[i].RequestID = req.ID
		m.slots = append(m.slots, slots[i])
	}
	return nil
}

func (m *memScheduling) find(pred func(*models.SchedulingRequest) bool) *models.SchedulingRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.reqs {
		if pred(r) {
			cp := *r
			return &cp
		}
	}
	return nil
}

func (m *memScheduling) FindRequestByTokenHash(_ context.Context, h string) (*models.SchedulingRequest, error) {
	return m.find(func(r *models.SchedulingRequest) bool { return r.TokenHash == h }), nil
}

func (m *memScheduling) FindRequest(_ context.Context, id uint) (*models.SchedulingRequest, error) {
	return m.find(func(r *models.SchedulingRequest) bool { return r.ID == id }), nil
}

func (m *memScheduling) LatestRequest(_ context.Context, appID uint) (*models.SchedulingRequest, error) {
	var out *models.SchedulingRequest
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.reqs {
		if r.ApplicationID == appID {
			cp := *r
			out = &cp
		}
	}
	return out, nil
}

func (m *memScheduling) ListSlots(_ context.Context, requestID uint) ([]models.SchedulingSlot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []models.SchedulingSlot
	for _, s := range m.slots {
		if s.RequestID == requestID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memScheduling) WithInterviewerLock(_ context.Context, _ []uint, fn func() error) error {
	m.lock.Lock()
	defer m.lock.Unlock()
	return fn()
}

func (m *memScheduling) MarkConfirmed(_ context.Context, requestID, slotID, interviewID uint, eventID string, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.reqs {
		if r.ID == requestID && r.Status == models.SchedulingStatusOpen {
			r.Status = models.SchedulingStatusConfirmed
			r.ConfirmedSlotID, r.SelectionInterviewID, r.CalendarEventID, r.ConfirmedAt = &slotID, &interviewID, &eventID, &now
			return true, nil
		}
	}
	return false, nil
}

type fakeApps map[uint]*models.UserApplicationStatus

func (f fakeApps) FindByID(id uint) (*models.UserApplicationStatus, error) { return f[id], nil }

type fakeMembers []models.CompanyUser

func (f fakeMembers) ListByCompanyID(companyID uint) ([]models.CompanyUser, error) {
	var out []models.CompanyUser
	for _, u := range f {
		if u.CompanyID == companyID {
			out = append(out, u)
		}
	}
	return out, nil
}

type fakeCompanies struct{}

func (fakeCompanies) FindByID(id uint) (*models.Company, error) {
	return &models.Company{ID: id, Name: "サンプル株式会社"}, nil
}

type fakeInterviews struct {
	mu      sync.Mutex
	err     error
	created []application.InterviewInput
}

func (f *fakeInterviews) CreateInterview(_ context.Context, companyID, applicationID uint, in application.InterviewInput) (*models.SelectionInterview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	f.created = append(f.created, in)
	return &models.SelectionInterview{ID: uint(len(f.created)), ApplicationID: applicationID, MeetingURL: in.MeetingURL}, nil
}

type fakeNotifier struct {
	mu      sync.Mutex
	notices []notification.Notice
}

func (f *fakeNotifier) Notify(n notification.Notice) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notices = append(f.notices, n)
}

func (f *fakeNotifier) last() notification.Notice {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.notices[len(f.notices)-1]
}

type schedFixture struct {
	svc        *SchedulingService
	conns      *memStore
	store      *memScheduling
	prov       *fakeProvider
	interviews *fakeInterviews
	notifier   *fakeNotifier
	now        time.Time
}

// 会社1: 面接官 7（A）, 8（B）, 9（未連携）。会社2: 面接官 20。
// 応募 100（学生 500）・101（学生 501）は会社1、応募 200 は会社2。
func newSchedFixture(t *testing.T) *schedFixture {
	t.Helper()
	conns := newMemStore()
	prov := &fakeProvider{busy: map[string][]Interval{}}
	members := fakeMembers{
		{ID: 7, CompanyID: 1, Name: "面接官A", Email: "a@example.com", Password: "x"},
		{ID: 8, CompanyID: 1, Name: "面接官B", Email: "b@example.com", Password: "x"},
		{ID: 9, CompanyID: 1, Name: "面接官C", Email: "c@example.com", Password: "x"},
		{ID: 20, CompanyID: 2, Name: "他社", Email: "o@example.com", Password: "x"},
	}
	conn := NewConnectionService(conns, fakeUsers{}, map[string]Provider{models.CalendarProviderGoogle: prov}, testEncKey)
	for _, id := range []uint{7, 8, 20} {
		enc, err := crypto.EncryptToken(tokenOf(id), testEncKey)
		if err != nil {
			t.Fatal(err)
		}
		_ = conns.SaveConnection(context.Background(), id, models.CalendarProviderGoogle, enc, "", time.Now())
	}
	apps := fakeApps{
		100: {ID: 100, UserID: 500, CompanyID: 1, Status: "document_passed"},
		101: {ID: 101, UserID: 501, CompanyID: 1, Status: "document_passed"},
		200: {ID: 200, UserID: 502, CompanyID: 2, Status: "applied"},
	}
	f := &schedFixture{
		conns: conns, store: &memScheduling{}, prov: prov, interviews: &fakeInterviews{}, notifier: &fakeNotifier{},
		now: at(4, 8, 0), // 2027-01-04（月）8:00 JST
	}
	f.svc = NewSchedulingService(conn, f.store, apps, members, fakeCompanies{}, f.interviews, f.notifier)
	f.svc.now = func() time.Time { return f.now }
	return f
}

func tokenOf(id uint) string { return "refresh-" + string(rune('A'+id)) }

func (f *schedFixture) create(t *testing.T, appID uint, ids ...uint) *RequestView {
	t.Helper()
	v, err := f.svc.Create(context.Background(), 1, 7, appID, CreateInput{
		Stage: "first", DurationMin: 60, WindowFrom: at(4, 0, 0), WindowTo: at(4, 13, 0), InterviewerIDs: ids,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return v
}

// linkToken は学生への通知のリンクからトークンを取り出す。
func (f *schedFixture) linkToken(t *testing.T) string {
	t.Helper()
	link := f.notifier.last().Link
	if !strings.HasPrefix(link, "/scheduling/") {
		t.Fatalf("リンク = %q", link)
	}
	return strings.TrimPrefix(link, "/scheduling/")
}

func TestScheduling_面接官全員の空きから候補を作り学生に知らせる(t *testing.T) {
	f := newSchedFixture(t)
	f.prov.busy[tokenOf(7)] = []Interval{{Start: at(4, 10, 0), End: at(4, 11, 0)}}
	f.prov.busy[tokenOf(8)] = []Interval{{Start: at(4, 11, 30), End: at(4, 12, 0)}}
	v := f.create(t, 100, 7, 8)
	got := starts(func() []Interval {
		var out []Interval
		for _, s := range v.Slots {
			out = append(out, Interval{Start: s.StartAt, End: s.EndAt})
		}
		return out
	}())
	// 8:00 の1時間後から。9:00〜10:00 / 9:30 は A の 10:00 に重なる / 12:00〜13:00
	want := []string{"01/04 09:00", "01/04 12:00"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("候補 = %v, want %v", got, want)
	}
	n := f.notifier.last()
	if n.UserID != 500 || n.Title != "面接の日時を選んでください" || !strings.Contains(n.Body, "サンプル株式会社") {
		t.Fatalf("通知が違う: %+v", n)
	}
	token := f.linkToken(t)
	if len(token) < 43 {
		t.Fatalf("トークンが短い: %q", token)
	}
	if req := f.store.reqs[0]; req.TokenHash == token || req.TokenHash != hashState(token) {
		t.Fatal("トークンは SHA-256 だけを保存する")
	}
}

func TestScheduling_作成できない場合(t *testing.T) {
	window := func(in CreateInput) CreateInput {
		if in.Stage == "" {
			in.Stage = "first"
		}
		if in.DurationMin == 0 {
			in.DurationMin = 60
		}
		if in.WindowFrom.IsZero() {
			in.WindowFrom, in.WindowTo = at(4, 0, 0), at(5, 0, 0)
		}
		return in
	}
	cases := []struct {
		name  string
		appID uint
		in    CreateInput
		setup func(f *schedFixture)
		want  error
	}{
		{name: "他社の応募", appID: 200, in: window(CreateInput{}), want: shared.ErrForbidden},
		{name: "段階が不正", appID: 100, in: window(CreateInput{Stage: "offer"}), want: ErrSchedulingInvalid},
		{name: "長さが15分単位でない", appID: 100, in: window(CreateInput{DurationMin: 50}), want: ErrSchedulingInvalid},
		{name: "期間が逆", appID: 100, in: window(CreateInput{WindowFrom: at(5, 0, 0), WindowTo: at(4, 0, 0)}), want: ErrSchedulingInvalid},
		{name: "期間が31日超", appID: 100, in: window(CreateInput{WindowFrom: at(4, 0, 0), WindowTo: at(4, 0, 0).AddDate(0, 0, 32)}), want: ErrSchedulingInvalid},
		{name: "未連携の面接官", appID: 100, in: window(CreateInput{InterviewerIDs: []uint{7, 9}}), want: ErrSchedulingInvalid},
		{name: "他社の面接官", appID: 100, in: window(CreateInput{InterviewerIDs: []uint{20}}), want: ErrSchedulingInvalid},
		{name: "空きが無い", appID: 100, in: window(CreateInput{}), want: ErrSchedulingInvalid, setup: func(f *schedFixture) {
			f.prov.busy[tokenOf(7)] = []Interval{{Start: at(4, 0, 0), End: at(6, 0, 0)}}
		}},
		{name: "カレンダーのAPIが失敗したら空きを仮定しない", appID: 100, in: window(CreateInput{}), want: ErrCalendarUnavailable, setup: func(f *schedFixture) {
			f.prov.freeBusyErr = errors.New("boom")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newSchedFixture(t)
			if tc.setup != nil {
				tc.setup(f)
			}
			if _, err := f.svc.Create(context.Background(), 1, 7, tc.appID, tc.in); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(f.store.reqs) != 0 || len(f.notifier.notices) != 0 {
				t.Fatal("保存・通知してはいけない")
			}
		})
	}
}

func TestScheduling_失効したtokenは連携を解除済みにする(t *testing.T) {
	f := newSchedFixture(t)
	f.prov.freeBusyErr = ErrTokenRevoked
	_, err := f.svc.Create(context.Background(), 1, 7, 100, CreateInput{Stage: "first", DurationMin: 60, WindowFrom: at(4, 0, 0), WindowTo: at(5, 0, 0)})
	if !errors.Is(err, ErrCalendarUnavailable) || !strings.Contains(err.Error(), "連携し直して") {
		t.Fatalf("err = %v", err)
	}
	if c, _ := f.conns.FindConnection(context.Background(), 7, models.CalendarProviderGoogle); c.Active() {
		t.Fatal("失効した連携が残っている")
	}
}

func TestScheduling_学生本人だけが候補を見られる(t *testing.T) {
	f := newSchedFixture(t)
	f.create(t, 100)
	token := f.linkToken(t)
	ctx := context.Background()
	v, err := f.svc.ForStudent(ctx, 500, token)
	if err != nil || v.Status != "open" || len(v.Slots) == 0 || v.CompanyName != "サンプル株式会社" {
		t.Fatalf("本人: %+v %v", v, err)
	}
	for name, tc := range map[string]struct {
		uid   uint
		token string
	}{
		"他の学生":    {501, token},
		"違うトークン":  {500, token + "x"},
		"空のトークン":  {500, ""},
		"未ログイン相当": {0, token},
	} {
		if _, err := f.svc.ForStudent(ctx, tc.uid, tc.token); !errors.Is(err, ErrSchedulingNotFound) {
			t.Errorf("%s: err = %v", name, err)
		}
		if _, err := f.svc.Confirm(ctx, tc.uid, tc.token, v.Slots[0].ID); !errors.Is(err, ErrSchedulingNotFound) {
			t.Errorf("%s: confirm err = %v", name, err)
		}
	}
	// 候補がすべて過ぎたら期限切れ
	f.now = at(5, 0, 0)
	if v, _ := f.svc.ForStudent(ctx, 500, token); v.Status != "expired" || len(v.Slots) != 0 {
		t.Fatalf("期限切れ: %+v", v)
	}
}

func TestScheduling_確定で予定と面接を作り通知する(t *testing.T) {
	f := newSchedFixture(t)
	created := f.create(t, 100, 7, 8)
	token := f.linkToken(t)
	slot := created.Slots[1]
	v, err := f.svc.Confirm(context.Background(), 500, token, slot.ID)
	if err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if v.Status != models.SchedulingStatusConfirmed || v.ConfirmedSlot == nil || v.ConfirmedSlot.ID != slot.ID {
		t.Fatalf("確定の表示が違う: %+v", v)
	}
	if len(f.prov.created) != 1 {
		t.Fatalf("予定を1件作る: %d", len(f.prov.created))
	}
	ev := f.prov.created[0]
	if !ev.Start.Equal(slot.StartAt) || len(ev.Attendees) != 1 || ev.Attendees[0] != "b@example.com" {
		t.Fatalf("予定が違う: %+v", ev)
	}
	if len(f.interviews.created) != 1 || f.interviews.created[0].MeetingProvider != "meet" ||
		f.interviews.created[0].MeetingURL != "https://meet.google.com/abc-defg-hij" || f.interviews.created[0].Stage != "first" {
		t.Fatalf("面接が違う: %+v", f.interviews.created)
	}
	if n := f.notifier.last(); n.UserID != 500 || n.Title != "面接の日時が確定しました" {
		t.Fatalf("確定の通知が違う: %+v", n)
	}
	// 2回目は 409
	if _, err := f.svc.Confirm(context.Background(), 500, token, slot.ID); !errors.Is(err, ErrSchedulingClosed) {
		t.Fatalf("2回目: %v", err)
	}
}

func TestScheduling_確定時に埋まっていれば409で予定を作らない(t *testing.T) {
	f := newSchedFixture(t)
	created := f.create(t, 100, 7, 8)
	token := f.linkToken(t)
	slot := created.Slots[0]
	// 候補を出した後に、面接官Bの予定が入った
	f.prov.busy[tokenOf(8)] = []Interval{{Start: slot.StartAt.Add(30 * time.Minute), End: slot.EndAt.Add(time.Hour)}}
	if _, err := f.svc.Confirm(context.Background(), 500, token, slot.ID); !errors.Is(err, ErrSlotTaken) {
		t.Fatalf("err = %v", err)
	}
	if len(f.prov.created) != 0 || len(f.interviews.created) != 0 {
		t.Fatal("予定・面接を作ってはいけない")
	}
	// 別の空いている候補なら確定できる
	if _, err := f.svc.Confirm(context.Background(), 500, token, created.Slots[len(created.Slots)-1].ID); err != nil {
		t.Fatalf("別の候補: %v", err)
	}
}

func TestScheduling_同じ面接官の同じ枠を2人が同時に選んでも1人だけ確定する(t *testing.T) {
	f := newSchedFixture(t)
	a := f.create(t, 100)
	tokenA := f.linkToken(t)
	b := f.create(t, 101)
	tokenB := f.linkToken(t)
	if !a.Slots[0].StartAt.Equal(b.Slots[0].StartAt) {
		t.Fatal("同じ枠を用意できていない")
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, c := range []struct {
		uid   uint
		token string
		slot  uint
	}{{500, tokenA, a.Slots[0].ID}, {501, tokenB, b.Slots[0].ID}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.svc.Confirm(context.Background(), c.uid, c.token, c.slot)
		}()
	}
	wg.Wait()
	ok, taken := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrSlotTaken):
			taken++
		default:
			t.Fatalf("想定外のエラー: %v", err)
		}
	}
	if ok != 1 || taken != 1 || len(f.prov.created) != 1 {
		t.Fatalf("成功 %d / 409 %d / 予定 %d（1/1/1 のはず）", ok, taken, len(f.prov.created))
	}
}

func TestScheduling_確定の途中で失敗したら予定を消して未確定のまま(t *testing.T) {
	cases := []struct {
		name  string
		setup func(f *schedFixture)
		want  error
	}{
		{name: "選考が終わっていた", want: ErrSchedulingClosed, setup: func(f *schedFixture) {
			f.interviews.err = application.ErrSelectionConflict
		}},
		{name: "Meet の URL が無い", want: ErrCalendarUnavailable, setup: func(f *schedFixture) { f.prov.noMeetURL = true }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newSchedFixture(t)
			created := f.create(t, 100)
			token := f.linkToken(t)
			tc.setup(f)
			if _, err := f.svc.Confirm(context.Background(), 500, token, created.Slots[0].ID); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(f.prov.deleted) != 1 {
				t.Fatalf("作った予定を消す: %v", f.prov.deleted)
			}
			if v, _ := f.svc.ForStudent(context.Background(), 500, token); v.Status != "open" {
				t.Fatalf("未確定のまま: %s", v.Status)
			}
		})
	}
}

func TestScheduling_新しい依頼で古いリンクは使えない(t *testing.T) {
	f := newSchedFixture(t)
	old := f.create(t, 100)
	oldToken := f.linkToken(t)
	f.create(t, 100)
	if _, err := f.svc.Confirm(context.Background(), 500, oldToken, old.Slots[0].ID); !errors.Is(err, ErrSchedulingClosed) {
		t.Fatalf("err = %v", err)
	}
}

func TestScheduling_時間帯の設定(t *testing.T) {
	f := newSchedFixture(t)
	ctx := context.Background()
	h, err := f.svc.Hours(ctx, 1)
	if err != nil || h.Start != "09:00" || h.End != "18:00" || h.TimeZone != "Asia/Tokyo" || len(h.Weekdays) != 5 {
		t.Fatalf("既定値: %+v %v", h, err)
	}
	for name, in := range map[string]HoursSetting{
		"時刻の形式":   {Weekdays: []int{1}, Start: "9時", End: "18:00", TimeZone: "Asia/Tokyo"},
		"開始が終了以降": {Weekdays: []int{1}, Start: "18:00", End: "09:00", TimeZone: "Asia/Tokyo"},
		"曜日なし":    {Start: "09:00", End: "18:00", TimeZone: "Asia/Tokyo"},
		"曜日の値":    {Weekdays: []int{7}, Start: "09:00", End: "18:00", TimeZone: "Asia/Tokyo"},
		"タイムゾーン":  {Weekdays: []int{1}, Start: "09:00", End: "18:00", TimeZone: "Mars/Base"},
	} {
		if _, err := f.svc.SaveHours(ctx, 1, in); !errors.Is(err, ErrSchedulingInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	saved, err := f.svc.SaveHours(ctx, 1, HoursSetting{Weekdays: []int{3, 1, 1}, Start: "13:00", End: "15:00", TimeZone: "Asia/Tokyo"})
	if err != nil || saved.Start != "13:00" || len(saved.Weekdays) != 2 {
		t.Fatalf("保存: %+v %v", saved, err)
	}
	// 保存した時間帯（月・水 13〜15 時）で候補を作る
	v, err := f.svc.Create(ctx, 1, 7, 100, CreateInput{Stage: "first", DurationMin: 60, WindowFrom: at(4, 0, 0), WindowTo: at(7, 0, 0)})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range v.Slots {
		got = append(got, s.StartAt.In(jst).Format("01/02 15:04"))
	}
	if strings.Join(got, ",") != "01/04 13:00,01/04 13:30,01/04 14:00,01/06 13:00,01/06 13:30,01/06 14:00" {
		t.Fatalf("候補 = %v", got)
	}
}

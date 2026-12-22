package calendar

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"Backend/internal/crypto"
	"Backend/internal/middleware"
	"Backend/internal/models"
)

const testEncKey = "test-encryption-key"

// memStore は ConnectionStore のフェイク。使い捨ての条件（未使用かつ期限内）は Repository と同じ。
type memStore struct {
	mu     sync.Mutex
	states map[string]*models.CalendarOAuthState
	conns  map[string]*models.CalendarConnection
}

func newMemStore() *memStore {
	return &memStore{states: map[string]*models.CalendarOAuthState{}, conns: map[string]*models.CalendarConnection{}}
}

func (m *memStore) CreateOAuthState(_ context.Context, st *models.CalendarOAuthState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *st
	m.states[st.StateHash] = &cp
	return nil
}

func (m *memStore) ConsumeOAuthState(_ context.Context, hash string, now time.Time) (*models.CalendarOAuthState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.states[hash]
	if !ok || st.ConsumedAt != nil || !st.ExpiresAt.After(now) {
		return nil, nil
	}
	st.ConsumedAt = &now
	cp := *st
	return &cp, nil
}

func connKey(uid uint, provider string) string { return fmt.Sprintf("%s:%d", provider, uid) }

func (m *memStore) SaveConnection(_ context.Context, uid uint, provider, enc, scopes string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.conns[connKey(uid, provider)] = &models.CalendarConnection{CompanyUserID: uid, Provider: provider, EncryptedRefreshToken: &enc, Scopes: scopes, ConnectedAt: &now}
	return nil
}

func (m *memStore) FindConnection(_ context.Context, uid uint, provider string) (*models.CalendarConnection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.conns[connKey(uid, provider)], nil
}

func (m *memStore) RevokeConnection(_ context.Context, uid uint, provider string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c := m.conns[connKey(uid, provider)]; c != nil {
		c.EncryptedRefreshToken = nil
		c.RevokedAt = &now
	}
	return nil
}

type fakeUsers map[uint]*models.CompanyUser

func (f fakeUsers) FindByID(id uint) (*models.CompanyUser, error) { return f[id], nil }

// fakeProvider は Provider のフェイク。受け取った code_verifier を覚える。
// カレンダーは refresh token ごとの予定の入った時間で表し、作った予定はその人の予定に足す。
type fakeProvider struct {
	grant        *Grant
	err          error
	gotVerifier  string
	exchangeCall int

	mu          sync.Mutex
	busy        map[string][]Interval
	freeBusyErr error
	createErr   error
	noMeetURL   bool
	created     []EventInput
	deleted     []string
}

func (f *fakeProvider) AuthURL(state, verifier string) string {
	return "https://accounts.google.com/o/oauth2/auth?state=" + url.QueryEscape(state)
}

func (f *fakeProvider) Exchange(_ context.Context, code, verifier string) (*Grant, error) {
	f.exchangeCall++
	f.gotVerifier = verifier
	return f.grant, f.err
}

func (f *fakeProvider) FreeBusy(_ context.Context, token string, from, to time.Time) ([]Interval, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.freeBusyErr != nil {
		return nil, f.freeBusyErr
	}
	var out []Interval
	for _, b := range f.busy[token] {
		if b.overlaps(from, to) {
			out = append(out, b)
		}
	}
	return out, nil
}

func (f *fakeProvider) CreateEvent(_ context.Context, token string, ev EventInput) (*CreatedEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return nil, f.createErr
	}
	if f.busy == nil {
		f.busy = map[string][]Interval{}
	}
	f.busy[token] = append(f.busy[token], Interval{Start: ev.Start, End: ev.End})
	f.created = append(f.created, ev)
	id := fmt.Sprintf("ev-%d", len(f.created))
	meet := "https://meet.google.com/abc-defg-hij"
	if f.noMeetURL {
		meet = ""
	}
	return &CreatedEvent{ID: id, MeetingURL: meet}, nil
}

func (f *fakeProvider) DeleteEvent(_ context.Context, token, eventID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, eventID)
	return nil
}

type fixture struct {
	svc   *ConnectionService
	store *memStore
	prov  *fakeProvider
	now   time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	t.Setenv("OAUTH_STATE_SECRET", "test-state-secret")
	store := newMemStore()
	prov := &fakeProvider{grant: &Grant{RefreshToken: "refresh-xyz", Scopes: []string{"a", "b"}}}
	users := fakeUsers{7: {ID: 7, CompanyID: 1}, 8: {ID: 8, CompanyID: 1}}
	svc := NewConnectionService(store, users, map[string]Provider{models.CalendarProviderGoogle: prov}, testEncKey)
	f := &fixture{svc: svc, store: store, prov: prov, now: time.Now()}
	svc.now = func() time.Time { return f.now }
	return f
}

// start は連携を始め、同意画面の URL から state を取り出す。
func (f *fixture) start(t *testing.T, uid uint) string {
	t.Helper()
	authURL, err := f.svc.Start(context.Background(), uid, models.CalendarProviderGoogle)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("state")
}

func TestConnectionService_連携してrefreshTokenを暗号化して保存する(t *testing.T) {
	f := newFixture(t)
	state := f.start(t, 7)
	if !IsCompanyStatePayload(state) {
		t.Fatalf("企業の state は company: で始まる: %q", state)
	}
	if err := f.svc.HandleCallback(context.Background(), state, "code-1"); err != nil {
		t.Fatalf("HandleCallback: %v", err)
	}
	conn, _ := f.store.FindConnection(context.Background(), 7, models.CalendarProviderGoogle)
	if !conn.Active() {
		t.Fatal("連携が保存されていない")
	}
	if strings.Contains(*conn.EncryptedRefreshToken, "refresh-xyz") {
		t.Fatal("refresh token を平文で保存している")
	}
	plain, err := crypto.DecryptToken(*conn.EncryptedRefreshToken, testEncKey)
	if err != nil || plain != "refresh-xyz" {
		t.Fatalf("復号した token = %q, %v", plain, err)
	}
	if conn.Scopes != "a b" {
		t.Fatalf("scopes = %q", conn.Scopes)
	}
	// PKCE: 開始時に保存した code_verifier を交換に渡す。
	st := f.storedState(t)
	verifier, _ := crypto.DecryptToken(st.EncryptedCodeVerifier, testEncKey)
	if verifier == "" || f.prov.gotVerifier != verifier {
		t.Fatalf("交換に渡した code_verifier が保存したものと違う")
	}
}

func (f *fixture) storedState(t *testing.T) *models.CalendarOAuthState {
	t.Helper()
	for _, st := range f.store.states {
		return st
	}
	t.Fatal("state が保存されていない")
	return nil
}

func TestConnectionService_stateを使い回せない(t *testing.T) {
	f := newFixture(t)
	state := f.start(t, 7)
	if err := f.svc.HandleCallback(context.Background(), state, "code-1"); err != nil {
		t.Fatalf("1回目: %v", err)
	}
	if err := f.svc.HandleCallback(context.Background(), state, "code-2"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("2回目は ErrInvalidState のはず: %v", err)
	}
	if f.prov.exchangeCall != 1 {
		t.Fatalf("2回目で交換してはいけない: %d 回", f.prov.exchangeCall)
	}
}

func TestConnectionService_同じstateが同時に来ても交換は1回だけ(t *testing.T) {
	f := newFixture(t)
	state := f.start(t, 7)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if f.svc.HandleCallback(context.Background(), state, "code") == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("成功は1回だけのはず: %d", ok)
	}
}

func TestConnectionService_不正なstateを拒否する(t *testing.T) {
	f := newFixture(t)
	valid := f.start(t, 7)
	// 他の面接官（8）の id に書き換えた state。署名が合わない。
	forged := strings.Replace(valid, "company:7|", "company:8|", 1)
	// 正しく署名されているが、保存していない state（DB に無い＝開始していない）。
	unsaved, err := middleware.GenerateSignedState("company:7")
	if err != nil {
		t.Fatal(err)
	}
	// 学生の連携の state。
	student, err := middleware.GenerateSignedState("7")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"空":        "",
		"署名の改ざん":   forged,
		"開始していない":  unsaved,
		"学生のstate": student,
		"形式違い":     "company:7",
	}
	for name, st := range cases {
		t.Run(name, func(t *testing.T) {
			if err := f.svc.HandleCallback(context.Background(), st, "code"); !errors.Is(err, ErrInvalidState) {
				t.Fatalf("ErrInvalidState のはず: %v", err)
			}
		})
	}
	if f.prov.exchangeCall != 0 {
		t.Fatal("不正な state で交換してはいけない")
	}
}

func TestConnectionService_期限切れのstateを拒否する(t *testing.T) {
	f := newFixture(t)
	state := f.start(t, 7)
	f.now = f.now.Add(stateTTL + time.Second)
	if err := f.svc.HandleCallback(context.Background(), state, "code"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("ErrInvalidState のはず: %v", err)
	}
}

func TestConnectionService_拒否されたらstateを使用済みにして保存しない(t *testing.T) {
	f := newFixture(t)
	state := f.start(t, 7)
	if err := f.svc.HandleCallback(context.Background(), state, ""); !errors.Is(err, ErrAuthDenied) {
		t.Fatalf("ErrAuthDenied のはず: %v", err)
	}
	if err := f.svc.HandleCallback(context.Background(), state, "code"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("拒否した後の state は使えない: %v", err)
	}
	if c, _ := f.store.FindConnection(context.Background(), 7, models.CalendarProviderGoogle); c != nil {
		t.Fatal("保存してはいけない")
	}
}

func TestConnectionService_保存しない場合(t *testing.T) {
	cases := []struct {
		name    string
		grant   *Grant
		err     error
		disable bool
		want    error
	}{
		{name: "権限が外された", err: ErrScopeMissing, want: ErrScopeMissing},
		{name: "refresh tokenが無い", grant: &Grant{Scopes: []string{"a"}}, want: ErrNoRefreshToken},
		{name: "アカウントが無効化された", disable: true, want: ErrInvalidState},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			if tc.grant != nil || tc.err != nil {
				f.prov.grant, f.prov.err = tc.grant, tc.err
			}
			state := f.start(t, 7)
			if tc.disable {
				now := time.Now()
				f.svc.users.(fakeUsers)[7].DisabledAt = &now
			}
			if err := f.svc.HandleCallback(context.Background(), state, "code"); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if c, _ := f.store.FindConnection(context.Background(), 7, models.CalendarProviderGoogle); c != nil {
				t.Fatal("保存してはいけない")
			}
		})
	}
}

func TestConnectionService_未対応と未設定(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.Start(context.Background(), 7, models.CalendarProviderMicrosoft); !errors.Is(err, ErrUnsupportedProvider) {
		t.Fatalf("Microsoft は未対応: %v", err)
	}
	if err := f.svc.Disconnect(context.Background(), 7, "outlook"); !errors.Is(err, ErrUnsupportedProvider) {
		t.Fatalf("未対応: %v", err)
	}
	f.svc.encKey = ""
	if _, err := f.svc.Start(context.Background(), 7, models.CalendarProviderGoogle); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("鍵が無ければ始めない: %v", err)
	}
}

func TestConnectionService_状態と解除(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	status := func() map[string]ConnectionStatus {
		t.Helper()
		list, err := f.svc.Status(ctx, 7)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]ConnectionStatus{}
		for _, s := range list {
			out[s.Provider] = s
		}
		return out
	}
	s := status()
	if !s["google"].Available || s["google"].Connected || s["microsoft"].Available {
		t.Fatalf("未連携の状態が違う: %+v", s)
	}
	if err := f.svc.HandleCallback(ctx, f.start(t, 7), "code"); err != nil {
		t.Fatal(err)
	}
	if s = status(); !s["google"].Connected || s["google"].ConnectedAt == nil {
		t.Fatalf("連携済みにならない: %+v", s)
	}
	// 他の面接官の連携は見えない。
	if other, _ := f.svc.Status(ctx, 8); other[0].Connected {
		t.Fatal("他の面接官の連携が見えている")
	}
	if err := f.svc.Disconnect(ctx, 7, models.CalendarProviderGoogle); err != nil {
		t.Fatal(err)
	}
	if s = status(); s["google"].Connected {
		t.Fatal("解除しても連携済みのまま")
	}
	if c, _ := f.store.FindConnection(ctx, 7, models.CalendarProviderGoogle); c.EncryptedRefreshToken != nil {
		t.Fatal("解除しても token が残っている")
	}
}

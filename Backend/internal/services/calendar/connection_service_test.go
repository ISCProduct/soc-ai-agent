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

func (m *memStore) ConsumeOAuthState(_ context.Context, hash string, encCode, completionHash *string, now time.Time) (*models.CalendarOAuthState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.states[hash]
	if !ok || st.ConsumedAt != nil || !st.ExpiresAt.After(now) {
		return nil, nil
	}
	st.ConsumedAt, st.EncryptedCode, st.CompletionHash = &now, encCode, completionHash
	cp := *st
	return &cp, nil
}

func (m *memStore) TakeCompletion(_ context.Context, completionHash string, now time.Time) (*models.CalendarOAuthState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, st := range m.states {
		if st.CompletionHash != nil && *st.CompletionHash == completionHash && st.CompletedAt == nil && st.ExpiresAt.After(now) {
			st.CompletedAt = &now
			cp := *st
			return &cp, nil
		}
	}
	return nil, nil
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
	svc := NewConnectionService(store, map[string]Provider{models.CalendarProviderGoogle: prov}, testEncKey)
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

func TestConnectionService_本人が完了コードを送るとrefreshTokenを暗号化して保存する(t *testing.T) {
	f := newFixture(t)
	state := f.start(t, 7)
	if !IsCompanyStatePayload(state) {
		t.Fatalf("企業の state は company: で始まる: %q", state)
	}
	completion, err := f.svc.HandleCallback(context.Background(), state, "code-1")
	if err != nil || len(completion) < 43 {
		t.Fatalf("HandleCallback: %q %v", completion, err)
	}
	// コールバックの時点では保存しない
	if c, _ := f.store.FindConnection(context.Background(), 7, models.CalendarProviderGoogle); c != nil || f.prov.exchangeCall != 0 {
		t.Fatal("コールバックで保存・交換してはいけない")
	}
	st := f.storedState(t)
	if st.EncryptedCode == nil || strings.Contains(*st.EncryptedCode, "code-1") || *st.CompletionHash == completion {
		t.Fatal("認可コードは暗号化し、完了コードは SHA-256 だけを置く")
	}
	if err := f.svc.Complete(context.Background(), 7, completion); err != nil {
		t.Fatalf("Complete: %v", err)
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
	verifier, _ := crypto.DecryptToken(st.EncryptedCodeVerifier, testEncKey)
	if verifier == "" || f.prov.gotVerifier != verifier {
		t.Fatalf("交換に渡した code_verifier が保存したものと違う")
	}
	// 完了コードも使い捨て
	if err := f.svc.Complete(context.Background(), 7, completion); !errors.Is(err, ErrInvalidState) || f.prov.exchangeCall != 1 {
		t.Fatalf("完了コードの使い回し: %v（交換 %d 回）", err, f.prov.exchangeCall)
	}
}

func TestConnectionService_他の面接官が完了コードを送っても保存しない(t *testing.T) {
	// 7 が始めた同意画面の URL を、別のブラウザの人が許可した。そのブラウザでログインしている面接官 8 が完了コードを送る。
	f := newFixture(t)
	completion, err := f.svc.HandleCallback(context.Background(), f.start(t, 7), "code-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Complete(context.Background(), 8, completion); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("ErrInvalidState のはず: %v", err)
	}
	if f.prov.exchangeCall != 0 {
		t.Fatal("交換してはいけない")
	}
	for _, uid := range []uint{7, 8} {
		if c, _ := f.store.FindConnection(context.Background(), uid, models.CalendarProviderGoogle); c != nil {
			t.Fatalf("面接官 %d に保存してはいけない", uid)
		}
	}
	// 送り間違えた後は、本人でも同じ完了コードは使えない（もう一度連携し直す）
	if err := f.svc.Complete(context.Background(), 7, completion); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("使用済み: %v", err)
	}
}

func TestConnectionService_期限切れの完了コードは使えない(t *testing.T) {
	f := newFixture(t)
	completion, err := f.svc.HandleCallback(context.Background(), f.start(t, 7), "code-1")
	if err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(stateTTL + time.Second)
	if err := f.svc.Complete(context.Background(), 7, completion); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("ErrInvalidState のはず: %v", err)
	}
	for _, c := range []string{"", "unknown", strings.Repeat("x", 200)} {
		if err := f.svc.Complete(context.Background(), 7, c); !errors.Is(err, ErrInvalidState) {
			t.Fatalf("%q: %v", c, err)
		}
	}
}

// connect はコールバックを通し、返った完了コードを uid の面接官として送る。
func (f *fixture) connect(t *testing.T, state string, uid uint) error {
	t.Helper()
	completion, err := f.svc.HandleCallback(context.Background(), state, "code-1")
	if err != nil {
		return err
	}
	return f.svc.Complete(context.Background(), uid, completion)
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
	if _, err := f.svc.HandleCallback(context.Background(), state, "code-1"); err != nil {
		t.Fatalf("1回目: %v", err)
	}
	if _, err := f.svc.HandleCallback(context.Background(), state, "code-2"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("2回目は ErrInvalidState のはず: %v", err)
	}
}

func TestConnectionService_同じstateが同時に来ても通るのは1回だけ(t *testing.T) {
	f := newFixture(t)
	state := f.start(t, 7)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.svc.HandleCallback(context.Background(), state, "code"); err == nil {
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
			if _, err := f.svc.HandleCallback(context.Background(), st, "code"); !errors.Is(err, ErrInvalidState) {
				t.Fatalf("ErrInvalidState のはず: %v", err)
			}
		})
	}
}

func TestConnectionService_期限切れのstateを拒否する(t *testing.T) {
	f := newFixture(t)
	state := f.start(t, 7)
	f.now = f.now.Add(stateTTL + time.Second)
	if _, err := f.svc.HandleCallback(context.Background(), state, "code"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("ErrInvalidState のはず: %v", err)
	}
}

func TestConnectionService_拒否されたらstateを使用済みにして完了コードを出さない(t *testing.T) {
	f := newFixture(t)
	state := f.start(t, 7)
	if c, err := f.svc.HandleCallback(context.Background(), state, ""); !errors.Is(err, ErrAuthDenied) || c != "" {
		t.Fatalf("ErrAuthDenied のはず: %q %v", c, err)
	}
	if _, err := f.svc.HandleCallback(context.Background(), state, "code"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("拒否した後の state は使えない: %v", err)
	}
}

func TestConnectionService_保存しない場合(t *testing.T) {
	cases := []struct {
		name  string
		grant *Grant
		err   error
		want  error
	}{
		{name: "権限が外された", err: ErrScopeMissing, want: ErrScopeMissing},
		{name: "refresh tokenが無い", grant: &Grant{Scopes: []string{"a"}}, want: ErrNoRefreshToken},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.prov.grant, f.prov.err = tc.grant, tc.err
			if err := f.connect(t, f.start(t, 7), 7); !errors.Is(err, tc.want) {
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
	if err := f.connect(t, f.start(t, 7), 7); err != nil {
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

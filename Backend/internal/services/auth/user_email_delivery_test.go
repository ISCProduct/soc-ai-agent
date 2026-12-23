package auth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"Backend/internal/models"
	"Backend/internal/queue"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// SOCAIAGENT-969: キューのワーカーから学生向けメールを送る処理。

type sentMail struct {
	kind, to, name, token, appURL string
}

// recordingMail は送信の代わりに記録する。
type recordingMail struct {
	mu   sync.Mutex
	sent []sentMail
}

func (m *recordingMail) add(s sentMail) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, s)
	return nil
}

func (m *recordingMail) SendVerificationEmailContext(_ context.Context, u *models.User, token, appURL string) error {
	return m.add(sentMail{"verification", u.Email, u.Name, token, appURL})
}

func (m *recordingMail) SendReVerificationEmailContext(_ context.Context, u *models.User, token, appURL string) error {
	return m.add(sentMail{"reverification", u.Email, u.Name, token, appURL})
}

func (m *recordingMail) SendRegistrationEmailContext(_ context.Context, email, token string) error {
	return m.add(sentMail{"registration", email, "", token, ""})
}

func (m *recordingMail) SendPasswordResetEmailContext(_ context.Context, email, token, appURL string) error {
	return m.add(sentMail{"reset", email, "", token, appURL})
}

func (m *recordingMail) all() []sentMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]sentMail(nil), m.sent...)
}

// memPendingRepo は仮登録をトークンで持つ（期限切れは引けない。実装の FindByToken と同じ）。
type memPendingRepo struct {
	pendingRepoAuthStub
	mu   sync.Mutex
	rows map[string]*models.PendingRegistration
}

func (r *memPendingRepo) Create(p *models.PendingRegistration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rows == nil {
		r.rows = map[string]*models.PendingRegistration{}
	}
	cp := *p
	r.rows[p.Token] = &cp
	return nil
}

func (r *memPendingRepo) FindByToken(token string) (*models.PendingRegistration, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.rows[token]
	if p == nil || !time.Now().Before(p.ExpiresAt) {
		return nil, nil
	}
	cp := *p
	return &cp, nil
}

type failingUserRepo struct{ userRepoAuthStub }

func (failingUserRepo) GetUserByID(uint) (*models.User, error) { return nil, errors.New("db down") }

func newDelivery(repo *userRepoAuthStub, pending *memPendingRepo, mail *recordingMail, now time.Time) *UserEmailDelivery {
	d := NewUserEmailDelivery(repo, pending, nil)
	d.mail = mail
	d.now = func() time.Time { return now }
	return d
}

func TestUserEmailDelivery_確認メールは今のトークンのときだけDBの宛先へ送る(t *testing.T) {
	t.Setenv("APP_URL", "https://app.example.test")
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	future, past := now.Add(time.Hour), now.Add(-time.Second)
	withdrawn := now.Add(-time.Hour)
	base := func() *models.User {
		return &models.User{ID: 7, Email: "db@example.com", Name: "DBの名前", EmailVerificationToken: "tok", EmailVerificationExpires: &future}
	}
	tests := []struct {
		name     string
		user     *models.User
		token    string
		wantSent bool
	}{
		{"今のトークン・期限内なら送る", base(), "tok", true},
		{"期限が無い（以前の行）なら送る", func() *models.User { u := base(); u.EmailVerificationExpires = nil; return u }(), "tok", true},
		{"再発行されて古いトークンなら送らない", base(), "old", false},
		{"期限切れなら送らない", func() *models.User { u := base(); u.EmailVerificationExpires = &past; return u }(), "tok", false},
		{"確認済みでトークンが消えていれば送らない", func() *models.User { u := base(); u.EmailVerificationToken = ""; return u }(), "", false},
		{"退会していれば送らない", func() *models.User { u := base(); u.WithdrawnAt = &withdrawn; return u }(), "tok", false},
		{"ユーザーがいなければ送らない", nil, "tok", false},
	}
	for _, tt := range tests {
		for _, kind := range []string{"verification", "reverification"} {
			t.Run(tt.name+"/"+kind, func(t *testing.T) {
				mail := &recordingMail{}
				d := newDelivery(&userRepoAuthStub{user: tt.user}, &memPendingRepo{}, mail, now)
				deliver := d.DeliverVerificationEmail
				if kind == "reverification" {
					deliver = d.DeliverReVerificationEmail
				}
				if err := deliver(context.Background(), 7, tt.token); err != nil {
					t.Fatalf("err = %v（送らないときもエラーにしない）", err)
				}
				sent := mail.all()
				if !tt.wantSent {
					if len(sent) != 0 {
						t.Fatalf("送った: %+v", sent)
					}
					return
				}
				want := sentMail{kind, "db@example.com", "DBの名前", "tok", "https://app.example.test"}
				if len(sent) != 1 || sent[0] != want {
					t.Fatalf("送信 = %+v, want %+v", sent, want)
				}
			})
		}
	}
}

func TestUserEmailDelivery_再設定メールはハッシュが一致し期限内のときだけ送る(t *testing.T) {
	t.Setenv("APP_URL", "https://app.example.test")
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	future, past := now.Add(time.Hour), now.Add(-time.Second)
	withdrawn := now.Add(-time.Hour)
	hash := hashPasswordResetToken("reset-token")
	base := func() *models.User {
		return &models.User{ID: 8, Email: "db@example.com", PasswordResetTokenHash: &hash, PasswordResetExpiresAt: &future}
	}
	tests := []struct {
		name     string
		user     *models.User
		token    string
		wantSent bool
	}{
		{"一致・期限内なら送る", base(), "reset-token", true},
		{"再発行されて古いトークンなら送らない", base(), "older-token", false},
		{"期限切れなら送らない", func() *models.User { u := base(); u.PasswordResetExpiresAt = &past; return u }(), "reset-token", false},
		{"使用済み（ハッシュが消えた）なら送らない", func() *models.User { u := base(); u.PasswordResetTokenHash = nil; return u }(), "reset-token", false},
		{"退会していれば送らない", func() *models.User { u := base(); u.WithdrawnAt = &withdrawn; return u }(), "reset-token", false},
		{"ユーザーがいなければ送らない", nil, "reset-token", false},
	}
	// 旧形式（SOCAIAGENT-969 より前）のジョブはユーザー ID を持たないので、メールアドレスで引いて同じ照合を通す
	deliveries := map[string]func(d *UserEmailDelivery, token string) error{
		"ID": func(d *UserEmailDelivery, token string) error {
			return d.DeliverPasswordResetEmail(context.Background(), 8, token)
		},
		"旧形式（メールアドレス）": func(d *UserEmailDelivery, token string) error {
			return d.DeliverLegacyPasswordResetEmail(context.Background(), "db@example.com", token)
		},
	}
	for how, deliver := range deliveries {
		for _, tt := range tests {
			t.Run(how+"/"+tt.name, func(t *testing.T) {
				mail := &recordingMail{}
				d := newDelivery(&userRepoAuthStub{user: tt.user}, &memPendingRepo{}, mail, now)
				if err := deliver(d, tt.token); err != nil {
					t.Fatalf("err = %v", err)
				}
				sent := mail.all()
				if !tt.wantSent {
					if len(sent) != 0 {
						t.Fatalf("送った: %+v", sent)
					}
					return
				}
				want := sentMail{"reset", "db@example.com", "", "reset-token", "https://app.example.test"}
				if len(sent) != 1 || sent[0] != want {
					t.Fatalf("送信 = %+v, want %+v", sent, want)
				}
			})
		}
	}
}

// 旧形式の再設定は、ジョブのメールアドレスのユーザーが見つからなければ送らない（別人へは送らない）。
func TestUserEmailDelivery_旧形式の再設定は該当ユーザーがいなければ送らない(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	future := now.Add(time.Hour)
	hash := hashPasswordResetToken("reset-token")
	user := &models.User{ID: 8, Email: "db@example.com", PasswordResetTokenHash: &hash, PasswordResetExpiresAt: &future}
	mail := &recordingMail{}
	d := newDelivery(&userRepoAuthStub{user: user}, &memPendingRepo{}, mail, now)
	if err := d.DeliverLegacyPasswordResetEmail(context.Background(), "other@example.com", "reset-token"); err != nil {
		t.Fatalf("err = %v", err)
	}
	if sent := mail.all(); len(sent) != 0 {
		t.Fatalf("送った: %+v", sent)
	}
}

func TestUserEmailDelivery_仮登録メールは期限内の仮登録の宛先へ送る(t *testing.T) {
	pending := &memPendingRepo{}
	_ = pending.Create(&models.PendingRegistration{Token: "reg-token", Email: "pending@example.com", ExpiresAt: time.Now().Add(time.Hour)})
	_ = pending.Create(&models.PendingRegistration{Token: "expired", Email: "old@example.com", ExpiresAt: time.Now().Add(-time.Second)})
	tests := []struct {
		name  string
		token string
		want  []sentMail
	}{
		{"期限内なら送る", "reg-token", []sentMail{{"registration", "pending@example.com", "", "reg-token", ""}}},
		{"期限切れなら送らない", "expired", nil},
		{"やり直して消えた仮登録なら送らない", "unknown", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mail := &recordingMail{}
			d := newDelivery(&userRepoAuthStub{}, pending, mail, time.Now())
			if err := d.DeliverRegistrationEmail(context.Background(), tt.token); err != nil {
				t.Fatalf("err = %v", err)
			}
			if got := mail.all(); len(got) != len(tt.want) || (len(got) == 1 && got[0] != tt.want[0]) {
				t.Fatalf("送信 = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestUserEmailDelivery_DBの失敗とジョブの打ち切りはエラーにして再試行させる(t *testing.T) {
	mail := &recordingMail{}
	d := NewUserEmailDelivery(&failingUserRepo{}, &memPendingRepo{}, nil)
	d.mail = mail
	if err := d.DeliverVerificationEmail(context.Background(), 7, "tok"); err == nil {
		t.Fatal("DB の失敗でエラーを返さない（再試行されない）")
	}
	if err := d.DeliverPasswordResetEmail(context.Background(), 7, "tok"); err == nil {
		t.Fatal("DB の失敗でエラーを返さない（再試行されない）")
	}

	future := time.Now().Add(time.Hour)
	ok := newDelivery(&userRepoAuthStub{user: &models.User{ID: 7, Email: "a@example.com", EmailVerificationToken: "tok", EmailVerificationExpires: &future}}, &memPendingRepo{}, mail, time.Now())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ok.DeliverVerificationEmail(ctx, 7, "tok"); !errors.Is(err, context.Canceled) {
		t.Fatalf("打ち切られたジョブで err = %v, want context.Canceled", err)
	}
	if len(mail.all()) != 0 {
		t.Fatalf("打ち切られたジョブで送った: %+v", mail.all())
	}
}

func TestUserEmailDelivery_メール送信が未設定なら送らない(t *testing.T) {
	future := time.Now().Add(time.Hour)
	d := NewUserEmailDelivery(&userRepoAuthStub{user: &models.User{ID: 7, EmailVerificationToken: "tok", EmailVerificationExpires: &future}}, &memPendingRepo{}, nil)
	for name, call := range map[string]func() error{
		"verification":   func() error { return d.DeliverVerificationEmail(context.Background(), 7, "tok") },
		"reverification": func() error { return d.DeliverReVerificationEmail(context.Background(), 7, "tok") },
		"reset":          func() error { return d.DeliverPasswordResetEmail(context.Background(), 7, "tok") },
		"registration":   func() error { return d.DeliverRegistrationEmail(context.Background(), "tok") },
	} {
		if err := call(); err != nil {
			t.Errorf("%s: err = %v（nil 参照で落ちず、エラーにもしない）", name, err)
		}
	}
}

// 投入 → asynq のワーカー → 送信 の経路を通し、メールで届いたトークンで再設定・仮登録の確認ができることを確かめる。
func TestUserEmailJobs_届いたトークンで再設定と仮登録の確認ができる(t *testing.T) {
	t.Setenv("TOKEN_ENCRYPTION_KEY", "test-sealing-key")
	t.Setenv("APP_URL", "https://app.example.test")
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	qc := queue.NewClient(rdb)
	t.Cleanup(func() { _ = qc.Close() })

	repo := &resetRepoStub{userRepoAuthStub: userRepoAuthStub{user: &models.User{ID: 3, Email: "student@example.com"}}}
	pending := &memPendingRepo{}
	svc := NewAuthService(repo, pending, nil)
	svc.SetJobEnqueuer(&queue.EnqueuerAdapter{Client: qc})

	mail := &recordingMail{}
	d := NewUserEmailDelivery(repo, pending, nil)
	d.mail = mail
	srv := queue.NewServer(rdb)
	srv.RegisterHandlers(d, nil, nil)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Shutdown)

	if err := svc.RequestPasswordReset("student@example.com"); err != nil {
		t.Fatalf("RequestPasswordReset: %v", err)
	}
	if err := svc.RequestRegistration("new@example.com"); err != nil {
		t.Fatalf("RequestRegistration: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(mail.all()) < 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	got := map[string]sentMail{}
	for _, m := range mail.all() {
		got[m.kind] = m
	}
	reset, reg := got["reset"], got["registration"]
	if reset.to != "student@example.com" || reset.appURL != "https://app.example.test" || reg.to != "new@example.com" {
		t.Fatalf("送信 = %+v", mail.all())
	}
	if err := svc.ResetPassword(reset.token, "newpassword1"); err != nil {
		t.Fatalf("届いたトークンで再設定できない: %v", err)
	}
	email, err := svc.ValidateRegistrationToken(reg.token)
	if err != nil || email != "new@example.com" {
		t.Fatalf("届いたトークンで仮登録を確認できない: email=%q err=%v", email, err)
	}
}

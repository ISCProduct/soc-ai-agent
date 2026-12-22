package companyauth

import (
	"context"
	"database/sql/driver"
	"errors"
	"sync"
	"testing"
	"time"

	"Backend/internal/idempotency"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

// 企業向けメールの永続キュー化（SOCAIAGENT-953）。

type fakeCompanyMailer struct {
	mu      sync.Mutex
	invites []string // 宛先|企業名|トークン
	resets  []string // 宛先|トークン
	keys    []string // 送信に届いた冪等キー（SOCAIAGENT-975）
	sent    chan struct{}
}

func (f *fakeCompanyMailer) SendCompanyUserInviteContext(ctx context.Context, email, companyName, token string) error {
	f.mu.Lock()
	f.keys = append(f.keys, idempotency.Key(ctx))
	f.invites = append(f.invites, email+"|"+companyName+"|"+token)
	f.mu.Unlock()
	f.signal()
	return nil
}

func (f *fakeCompanyMailer) SendCompanyUserPasswordResetContext(ctx context.Context, email, token string) error {
	f.mu.Lock()
	f.keys = append(f.keys, idempotency.Key(ctx))
	f.resets = append(f.resets, email+"|"+token)
	f.mu.Unlock()
	f.signal()
	return nil
}

func (f *fakeCompanyMailer) signal() {
	if f.sent != nil {
		f.sent <- struct{}{}
	}
}

func (f *fakeCompanyMailer) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.invites), len(f.resets)
}

type fakeCompanyEmailJobs struct {
	mu      sync.Mutex
	invites []uint
	resets  []uint
	tokens  []string
	err     error
	called  chan struct{}
}

func (f *fakeCompanyEmailJobs) EnqueueCompanyInvite(id uint, token string) error {
	f.mu.Lock()
	f.invites = append(f.invites, id)
	f.tokens = append(f.tokens, token)
	f.mu.Unlock()
	if f.called != nil {
		f.called <- struct{}{}
	}
	return f.err
}

func (f *fakeCompanyEmailJobs) EnqueueCompanyPasswordReset(id uint, token string) error {
	f.mu.Lock()
	f.resets = append(f.resets, id)
	f.tokens = append(f.tokens, token)
	f.mu.Unlock()
	if f.called != nil {
		f.called <- struct{}{}
	}
	return f.err
}

func expectInviteNewUser(mock sqlmock.Sqlmock) {
	mock.ExpectQuery("SELECT \\* FROM `companies`").
		WithArgs(uint(10), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "is_verified"}).AddRow(10, "デモ株式会社", true))
	mock.ExpectQuery("SELECT \\* FROM `company_users`").
		WithArgs("hr@example.com", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `company_users`").WillReturnResult(sqlmock.NewResult(21, 1))
	mock.ExpectCommit()
}

func TestInvite_メールの送り方(t *testing.T) {
	cases := []struct {
		name        string
		jobs        *fakeCompanyEmailJobs
		wantEnqueue int
		wantDirect  int
	}{
		{"ジョブ無し(Redis無し)は今と同じく直接送る", nil, 0, 1},
		{"ジョブがあれば投入だけで直接送らない", &fakeCompanyEmailJobs{}, 1, 0},
		{"投入に失敗したら直接送る", &fakeCompanyEmailJobs{err: errors.New("redis down")}, 1, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newCompanyAuthTestDB(t)
			svc := newTestService(t, db)
			mailer := &fakeCompanyMailer{}
			svc.email = mailer
			if tc.jobs != nil {
				svc.SetJobEnqueuer(tc.jobs)
			}
			expectInviteNewUser(mock)

			user, err := svc.Invite(10, InviteRequest{Email: "hr@example.com", Name: "担当者"})
			if err != nil {
				t.Fatalf("invite: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("unmet expectations: %v", err)
			}
			if tc.jobs != nil {
				if len(tc.jobs.invites) != tc.wantEnqueue || tc.jobs.invites[0] != user.ID {
					t.Fatalf("投入=%v, want %d 件 (id=%d)", tc.jobs.invites, tc.wantEnqueue, user.ID)
				}
				// DB にはハッシュ、ジョブには同じトークンの平文を渡す（暗号化は queue 側）。
				if hashToken(tc.jobs.tokens[0]) != *user.InviteTokenHash {
					t.Fatal("投入したトークンが保存した招待のハッシュと一致しない")
				}
			}
			if invites, _ := mailer.counts(); invites != tc.wantDirect {
				t.Fatalf("直接送信=%d, want %d", invites, tc.wantDirect)
			}
		})
	}
}

func expectResetForRegisteredUser(mock sqlmock.Sqlmock) {
	mock.ExpectQuery("SELECT \\* FROM `company_users`").
		WithArgs("hr@example.com", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "company_id", "email", "password"}).
			AddRow(1, 10, "hr@example.com", "hashed"))
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `company_users` SET").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
}

func TestRequestPasswordReset_ジョブがあれば投入し直接送らない(t *testing.T) {
	db, mock := newCompanyAuthTestDB(t)
	svc := newTestService(t, db)
	svc.now = fixedNow
	mailer := &fakeCompanyMailer{sent: make(chan struct{}, 1)}
	svc.email = mailer
	jobs := &fakeCompanyEmailJobs{called: make(chan struct{}, 1)}
	svc.SetJobEnqueuer(jobs)
	expectResetForRegisteredUser(mock)

	if err := svc.RequestPasswordReset(ForgotPasswordRequest{Email: "hr@example.com"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 応答時間で登録有無が漏れないよう、投入もリクエストパスの外で行う。
	select {
	case <-jobs.called:
	case <-time.After(3 * time.Second):
		t.Fatal("再設定メールのジョブが投入されない")
	}
	if jobs.resets[0] != 1 {
		t.Fatalf("投入した company_user_id=%d, want 1", jobs.resets[0])
	}
	select {
	case <-mailer.sent:
		t.Fatal("ジョブがあるのに直接送った")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestRequestPasswordReset_投入に失敗したら直接送る(t *testing.T) {
	db, mock := newCompanyAuthTestDB(t)
	svc := newTestService(t, db)
	svc.now = fixedNow
	mailer := &fakeCompanyMailer{sent: make(chan struct{}, 1)}
	svc.email = mailer
	svc.SetJobEnqueuer(&fakeCompanyEmailJobs{err: errors.New("redis down")})
	expectResetForRegisteredUser(mock)

	if err := svc.RequestPasswordReset(ForgotPasswordRequest{Email: "hr@example.com"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	select {
	case <-mailer.sent:
	case <-time.After(3 * time.Second):
		t.Fatal("投入失敗時に直接送っていない")
	}
}

func TestDeliverCompanyInvite(t *testing.T) {
	now := fixedNow()
	valid := hashToken("tok")
	stale := hashToken("old")
	future, past := now.Add(time.Hour), now.Add(-time.Hour)
	cases := []struct {
		name     string
		hash     *string
		expires  *time.Time
		disabled *time.Time
		wantSend bool
	}{
		{"今の招待と一致すれば送る", &valid, &future, nil, true},
		{"再招待で古くなったトークンは送らない", &stale, &future, nil, false},
		{"受諾済み(ハッシュ無し)は送らない", nil, nil, nil, false},
		{"期限切れは送らない", &valid, &past, nil, false},
		{"無効化済みは送らない", &valid, &future, &past, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newCompanyAuthTestDB(t)
			svc := newTestService(t, db)
			svc.now = fixedNow
			mailer := &fakeCompanyMailer{}
			svc.email = mailer
			mock.ExpectQuery("SELECT \\* FROM `company_users`").
				WithArgs(uint(11), 1).
				WillReturnRows(sqlmock.NewRows([]string{"id", "company_id", "email", "invite_token_hash", "invite_expires_at", "disabled_at"}).
					AddRow(11, 10, "hr@example.com", tc.hash, tc.expires, tc.disabled))
			if tc.wantSend {
				mock.ExpectQuery("SELECT \\* FROM `companies`").
					WithArgs(uint(10), 1).
					WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(10, "デモ株式会社"))
			}

			// キューのワーカーが載せた冪等キーが、メール送信まで届く（SOCAIAGENT-975）
			ctx := idempotency.WithKey(context.Background(), "email:company_invite/job-1")
			if err := svc.DeliverCompanyInvite(ctx, 11, "tok"); err != nil {
				t.Fatalf("deliver: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("unmet expectations: %v", err)
			}
			if tc.wantSend {
				if len(mailer.invites) != 1 || mailer.invites[0] != "hr@example.com|デモ株式会社|tok" {
					t.Fatalf("送信=%v", mailer.invites)
				}
				if len(mailer.keys) != 1 || mailer.keys[0] != "email:company_invite/job-1" {
					t.Fatalf("冪等キー=%v, want ジョブの ctx のキー", mailer.keys)
				}
			} else if len(mailer.invites) != 0 {
				t.Fatalf("送ってはいけない: %v", mailer.invites)
			}
		})
	}
}

func TestDeliverCompanyInvite_アカウントが消えていれば送らない(t *testing.T) {
	db, mock := newCompanyAuthTestDB(t)
	svc := newTestService(t, db)
	mailer := &fakeCompanyMailer{}
	svc.email = mailer
	mock.ExpectQuery("SELECT \\* FROM `company_users`").
		WithArgs(uint(11), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	if err := svc.DeliverCompanyInvite(context.Background(), 11, "tok"); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	if len(mailer.invites) != 0 {
		t.Fatalf("送ってはいけない: %v", mailer.invites)
	}
}

func TestDeliverCompanyPasswordReset(t *testing.T) {
	now := fixedNow()
	valid := hashToken("tok")
	stale := hashToken("old")
	future, past := now.Add(time.Hour), now.Add(-time.Hour)
	cases := []struct {
		name     string
		hash     *string
		expires  *time.Time
		disabled *time.Time
		wantSend bool
	}{
		{"今のトークンと一致すれば送る", &valid, &future, nil, true},
		{"再発行で古くなったトークンは送らない", &stale, &future, nil, false},
		{"使用済み(ハッシュ無し)は送らない", nil, nil, nil, false},
		{"期限切れは送らない", &valid, &past, nil, false},
		{"無効化済みは送らない", &valid, &future, &past, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newCompanyAuthTestDB(t)
			svc := newTestService(t, db)
			svc.now = fixedNow
			mailer := &fakeCompanyMailer{}
			svc.email = mailer
			mock.ExpectQuery("SELECT \\* FROM `company_users`").
				WithArgs(uint(12), 1).
				WillReturnRows(sqlmock.NewRows([]string{"id", "company_id", "email", "password", "password_reset_token_hash", "password_reset_expires_at", "disabled_at"}).
					AddRow(12, 10, "hr@example.com", "hashed", tc.hash, tc.expires, tc.disabled))

			ctx := idempotency.WithKey(context.Background(), "email:company_password_reset/job-2")
			if err := svc.DeliverCompanyPasswordReset(ctx, 12, "tok"); err != nil {
				t.Fatalf("deliver: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("unmet expectations: %v", err)
			}
			if tc.wantSend {
				if len(mailer.resets) != 1 || mailer.resets[0] != "hr@example.com|tok" {
					t.Fatalf("送信=%v", mailer.resets)
				}
				if len(mailer.keys) != 1 || mailer.keys[0] != "email:company_password_reset/job-2" {
					t.Fatalf("冪等キー=%v, want ジョブの ctx のキー", mailer.keys)
				}
			} else if len(mailer.resets) != 0 {
				t.Fatalf("送ってはいけない: %v", mailer.resets)
			}
		})
	}
}

func TestDeliverCompanyEmail_打ち切られたctxでは送らない(t *testing.T) {
	now := fixedNow()
	valid := hashToken("tok")
	future := now.Add(time.Hour)
	cases := []struct {
		name    string
		cols    []string
		row     []driverValue
		deliver func(*CompanyUserService, context.Context) error
	}{
		{"招待", []string{"id", "company_id", "email", "invite_token_hash", "invite_expires_at"},
			[]driverValue{11, 10, "hr@example.com", valid, future},
			func(s *CompanyUserService, ctx context.Context) error { return s.DeliverCompanyInvite(ctx, 11, "tok") }},
		{"再設定", []string{"id", "company_id", "email", "password", "password_reset_token_hash", "password_reset_expires_at"},
			[]driverValue{11, 10, "hr@example.com", "hashed", valid, future},
			func(s *CompanyUserService, ctx context.Context) error {
				return s.DeliverCompanyPasswordReset(ctx, 11, "tok")
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newCompanyAuthTestDB(t)
			svc := newTestService(t, db)
			svc.now = fixedNow
			mailer := &fakeCompanyMailer{}
			svc.email = mailer
			mock.ExpectQuery("SELECT \\* FROM `company_users`").
				WillReturnRows(sqlmock.NewRows(tc.cols).AddRow(tc.row...))
			mock.ExpectQuery("SELECT \\* FROM `companies`").
				WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(10, "デモ株式会社"))
			ctx, cancel := context.WithCancel(context.Background())
			cancel()

			if err := tc.deliver(svc, ctx); !errors.Is(err, context.Canceled) {
				t.Fatalf("err=%v, want context.Canceled", err)
			}
			if invites, resets := mailer.counts(); invites+resets != 0 {
				t.Fatalf("打ち切り後に送った: invites=%d resets=%d", invites, resets)
			}
		})
	}
}

type driverValue = driver.Value

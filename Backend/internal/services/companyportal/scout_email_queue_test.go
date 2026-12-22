package companyportal

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"Backend/internal/idempotency"
	"Backend/internal/models"
)

// スカウト通知メールの永続キュー化（SOCAIAGENT-953）。

type fakeScoutEmailJobs struct {
	mu    sync.Mutex
	calls []string
	ids   [][2]uint
	err   error
}

func (f *fakeScoutEmailJobs) EnqueueScoutOffer(scoutID, userID uint, message string) error {
	f.mu.Lock()
	f.calls = append(f.calls, message)
	f.ids = append(f.ids, [2]uint{scoutID, userID})
	f.mu.Unlock()
	return f.err
}

// blockingMailer はメール基盤が応答しない状態を真似る（release を閉じるまで返らない）。
type blockingMailer struct {
	release chan struct{}
	fakeMailer
}

func (b *blockingMailer) SendScoutOfferEmailContext(ctx context.Context, to, name, company, message, appURL string) error {
	<-b.release
	return b.fakeMailer.SendScoutOfferEmailContext(ctx, to, name, company, message, appURL)
}

func newScoutServiceForQueue(mailer scoutMailer, student *models.User) (*ScoutService, *fakeScoutStore) {
	store := newFakeScoutStore()
	_ = store.CreateTemplate(&models.ScoutTemplate{
		CompanyID: 1, Title: "案内", Body: "{{学生名}} さん / {{企業名}}", CreatedBy: 9,
	})
	svc := NewScoutService(
		store,
		fakeVisible{ok: true},
		fakeUserReader{user: student},
		fakeCompanyReader{company: &models.Company{ID: 1, Name: "デモ株式会社"}},
		mailer,
		"http://localhost:3000",
	)
	return svc, store
}

func TestScoutService_Send_ジョブがあればメール送信を待たずに返る(t *testing.T) {
	mailer := &blockingMailer{release: make(chan struct{})}
	defer close(mailer.release)
	svc, _ := newScoutServiceForQueue(mailer, &models.User{ID: 101, Name: "山田", Email: "a@example.com"})
	jobs := &fakeScoutEmailJobs{}
	svc.SetJobEnqueuer(jobs)

	done := make(chan *SendScoutResult, 1)
	go func() {
		res, err := svc.Send(context.Background(), 1, 9, SendScoutInput{UserID: 101, TemplateID: 1})
		if err != nil {
			t.Errorf("send: %v", err)
		}
		done <- res
	}()
	var res *SendScoutResult
	select {
	case res = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("メール基盤が応答しないとスカウト送信 API が返らない")
	}
	if res == nil || res.Scout == nil {
		t.Fatal("スカウトが返らない")
	}
	if len(jobs.calls) != 1 || jobs.ids[0] != [2]uint{res.Scout.ID, 101} {
		t.Fatalf("投入=%v %v", jobs.ids, jobs.calls)
	}
	// 学生へのメール本文は実名入り（企業に残す文面とは別）。投入時に渡し、queue 側で暗号化する。
	if jobs.calls[0] != "山田 さん / デモ株式会社" {
		t.Fatalf("投入した本文: %q", jobs.calls[0])
	}
	if mailer.sent != 0 {
		t.Fatal("ジョブがあるのに直接送った")
	}
}

func TestScoutService_Send_投入に失敗したら直接送る(t *testing.T) {
	mailer := &fakeMailer{}
	svc, _ := newScoutServiceForQueue(mailer, &models.User{ID: 101, Name: "山田", Email: "a@example.com"})
	svc.SetJobEnqueuer(&fakeScoutEmailJobs{err: errors.New("redis down")})

	if _, err := svc.Send(context.Background(), 1, 9, SendScoutInput{UserID: 101, TemplateID: 1}); err != nil {
		t.Fatal(err)
	}
	if mailer.sent != 1 || mailer.lastBody != "山田 さん / デモ株式会社" {
		t.Fatalf("直接送信 sent=%d body=%q", mailer.sent, mailer.lastBody)
	}
}

func TestScoutService_Send_ゲストとメール無しは投入しない(t *testing.T) {
	cases := []struct {
		name    string
		student *models.User
	}{
		{"ゲスト", &models.User{ID: 101, Name: "山田", Email: "a@example.com", IsGuest: true}},
		{"メール無し", &models.User{ID: 101, Name: "山田"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := newScoutServiceForQueue(&fakeMailer{}, tc.student)
			jobs := &fakeScoutEmailJobs{}
			svc.SetJobEnqueuer(jobs)
			if _, err := svc.Send(context.Background(), 1, 9, SendScoutInput{UserID: 101, TemplateID: 1}); err != nil {
				t.Fatal(err)
			}
			if len(jobs.calls) != 0 {
				t.Fatalf("投入してはいけない: %v", jobs.calls)
			}
		})
	}
}

func TestScoutService_DeliverScoutOffer(t *testing.T) {
	cases := []struct {
		name     string
		student  *models.User
		scoutID  uint
		blocked  bool
		wantSend bool
	}{
		{"学生へ実名入りの本文で送る", &models.User{ID: 101, Name: "山田", Email: "a@example.com"}, 1, false, true},
		{"スカウトが消えていれば送らない", &models.User{ID: 101, Name: "山田", Email: "a@example.com"}, 99, false, false},
		{"学生が消えていれば送らない", nil, 1, false, false},
		{"ゲストには送らない", &models.User{ID: 101, Email: "a@example.com", IsGuest: true}, 1, false, false},
		{"送信前にブロックされたら送らない", &models.User{ID: 101, Name: "山田", Email: "a@example.com"}, 1, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mailer := &fakeMailer{}
			svc, store := newScoutServiceForQueue(mailer, tc.student)
			store.scouts = []models.Scout{{ID: 1, CompanyID: 1, UserID: 101, Status: models.ScoutStatusSent}}
			if tc.blocked {
				_ = store.BlockCompany(101, 1)
			}

			// キューのワーカーが載せた冪等キーが、メール送信まで届く（SOCAIAGENT-975）
			ctx := idempotency.WithKey(context.Background(), "email:scout_offer/job-3")
			if err := svc.DeliverScoutOffer(ctx, tc.scoutID, 101, "山田 さん / デモ株式会社"); err != nil {
				t.Fatalf("deliver: %v", err)
			}
			if tc.wantSend {
				if mailer.sent != 1 || mailer.lastBody != "山田 さん / デモ株式会社" {
					t.Fatalf("sent=%d body=%q", mailer.sent, mailer.lastBody)
				}
				if mailer.lastKey != "email:scout_offer/job-3" {
					t.Fatalf("冪等キー=%q, want ジョブの ctx のキー", mailer.lastKey)
				}
			} else if mailer.sent != 0 {
				t.Fatalf("送ってはいけない: sent=%d", mailer.sent)
			}
		})
	}
}

type failingMailer struct{ fakeMailer }

func (f *failingMailer) SendScoutOfferEmailContext(context.Context, string, string, string, string, string) error {
	return errors.New("mail provider unavailable")
}

func TestScoutService_DeliverScoutOffer_送信失敗はエラーを返して再試行させる(t *testing.T) {
	svc, store := newScoutServiceForQueue(&failingMailer{}, &models.User{ID: 101, Name: "山田", Email: "a@example.com"})
	store.scouts = []models.Scout{{ID: 1, CompanyID: 1, UserID: 101, Status: models.ScoutStatusSent}}
	if err := svc.DeliverScoutOffer(context.Background(), 1, 101, "本文"); err == nil {
		t.Fatal("送信失敗を握りつぶすと asynq が再試行しない")
	}
}

func TestScoutService_DeliverScoutOffer_送信前に公開オフにしたら送らない(t *testing.T) {
	mailer := &fakeMailer{}
	svc, store := newScoutServiceForQueue(mailer, &models.User{ID: 101, Name: "山田", Email: "a@example.com"})
	store.scouts = []models.Scout{{ID: 1, CompanyID: 1, UserID: 101, Status: models.ScoutStatusSent}}
	// 投入後に学生が公開をやめた（退会・ゲスト化も IsVisible が false になる）。
	svc.visible = fakeVisible{ok: false}

	if err := svc.DeliverScoutOffer(context.Background(), 1, 101, "山田 さん / デモ株式会社"); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	if mailer.sent != 0 {
		t.Fatalf("公開をやめた学生へ送った: sent=%d", mailer.sent)
	}
}

func TestScoutService_DeliverScoutOffer_打ち切られたctxでは送らない(t *testing.T) {
	mailer := &fakeMailer{}
	svc, store := newScoutServiceForQueue(mailer, &models.User{ID: 101, Name: "山田", Email: "a@example.com"})
	store.scouts = []models.Scout{{ID: 1, CompanyID: 1, UserID: 101, Status: models.ScoutStatusSent}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := svc.DeliverScoutOffer(ctx, 1, 101, "本文"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v, want context.Canceled", err)
	}
	if mailer.sent != 0 {
		t.Fatalf("打ち切り後に送った: sent=%d", mailer.sent)
	}
}

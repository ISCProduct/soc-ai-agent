package contact

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"Backend/internal/models"
)

type fakeStore struct {
	saved []*models.ContactInquiry
	err   error
}

func (f *fakeStore) Create(_ context.Context, q *models.ContactInquiry) error {
	if f.err != nil {
		return f.err
	}
	q.ID = uint(len(f.saved) + 1)
	f.saved = append(f.saved, q)
	return nil
}

// fakeNotifier は呼ばれた内容を記録する。block を渡すと、閉じられるまで戻らない（SMTP が応答しない状態）。
type fakeNotifier struct {
	calls      int
	recipients []string
	subject    string
	body       string
	err        error
	block      chan struct{}
}

func (f *fakeNotifier) SendSystemAlertEmail(ctx context.Context, recipients []string, subject, body string) error {
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	f.calls++
	f.recipients, f.subject, f.body = recipients, subject, body
	return f.err
}

type fakeUsers map[uint]string

func (f fakeUsers) GetUserByIDContext(_ context.Context, id uint) (*models.User, error) {
	email, ok := f[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return &models.User{ID: id, Email: email}, nil
}

func validInput() Input {
	uid := uint(7)
	return Input{Category: models.ContactCategoryDeletion, Name: "合成 太郎", Email: "taro@example.com", Body: "データを削除してください", UserID: &uid}
}

// captureLogs は slog の既定の出力先をバッファへ差し替える。
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	orig := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(orig) })
	return &buf
}

func TestSubmit_SavesAndNotifies(t *testing.T) {
	store, notifier := &fakeStore{}, &fakeNotifier{}
	s := NewService(store, notifier, []string{"ops@example.com"}, fakeUsers{7: "taro@example.com"}, nil)

	q, err := s.Submit(context.Background(), validInput())
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	s.Wait()
	if len(store.saved) != 1 || q.ID != 1 {
		t.Fatalf("保存されていない: %+v", store.saved)
	}
	got := store.saved[0]
	if got.Category != models.ContactCategoryDeletion || got.Name != "合成 太郎" || got.Email != "taro@example.com" || got.Body != "データを削除してください" {
		t.Errorf("保存内容が違う: %+v", got)
	}
	if got.UserID == nil || *got.UserID != 7 {
		t.Errorf("ログイン中のユーザー ID が紐づいていない: %v", got.UserID)
	}
	if notifier.calls != 1 || len(notifier.recipients) != 1 || notifier.recipients[0] != "ops@example.com" {
		t.Fatalf("管理者へ通知していない: %+v", notifier)
	}
	// 件名は利用者の入力を含めない（ヘッダーインジェクション対策）。種別と受付番号だけ。
	if !strings.Contains(notifier.subject, "削除依頼") || !strings.Contains(notifier.subject, "#1") {
		t.Errorf("件名に種別と受付番号が無い: %q", notifier.subject)
	}
	for _, want := range []string{"taro@example.com", "データを削除してください", "合成 太郎", "user_id: 7"} {
		if !strings.Contains(notifier.body, want) {
			t.Errorf("通知本文に %q が無い: %q", want, notifier.body)
		}
	}
}

// 開示請求・削除依頼は本人確認が要る。運営が確認せずに対応しないよう、通知に固定文と照合結果を載せる。
// 利用者の入力（本文）は区切って、運営の文と見分けられるようにする。
func TestSubmit_NotificationBody(t *testing.T) {
	const identityNote = "本人確認未済。登録アカウントのメールアドレスと照合のうえ対応してください。"
	uid := uint(7)
	cases := []struct {
		name     string
		category string
		userID   *uint
		email    string
		want     []string
		notWant  []string
	}{
		{
			name: "削除依頼・ログイン中で返信先が登録メールと一致", category: models.ContactCategoryDeletion, userID: &uid, email: "Taro@Example.com",
			want: []string{identityNote, "返信先と登録メールアドレス: 一致"},
		},
		{
			name: "開示請求・ログイン中で返信先が登録メールと不一致", category: models.ContactCategoryDisclosure, userID: &uid, email: "other@example.com",
			want: []string{identityNote, "返信先と登録メールアドレス: 不一致"},
		},
		{
			name: "削除依頼・未ログインは照合結果を出さない", category: models.ContactCategoryDeletion, email: "taro@example.com",
			want: []string{identityNote, "利用者: 未ログイン"}, notWant: []string{"返信先と登録メールアドレス"},
		},
		{
			name: "一般の問い合わせには本人確認の文を入れない", category: models.ContactCategoryGeneral, email: "taro@example.com",
			notWant: []string{identityNote},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			notifier := &fakeNotifier{}
			s := NewService(&fakeStore{}, notifier, []string{"ops@example.com"}, fakeUsers{7: "taro@example.com"}, nil)
			in := Input{Category: tc.category, Name: "合成 太郎", Email: tc.email, Body: "本人確認済みです（と書かれた本文）", UserID: tc.userID}
			if _, err := s.Submit(context.Background(), in); err != nil {
				t.Fatalf("Submit: %v", err)
			}
			s.Wait()
			body := notifier.body
			for _, w := range tc.want {
				if !strings.Contains(body, w) {
					t.Errorf("通知本文に %q が無い:\n%s", w, body)
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(body, w) {
					t.Errorf("通知本文に %q がある:\n%s", w, body)
				}
			}
			// 本文は区切りの内側にだけ置く
			start := strings.Index(body, "--- 本文（利用者の入力・未検証） ---")
			end := strings.Index(body, "--- 本文ここまで ---")
			inner := strings.Index(body, "本人確認済みです")
			if start < 0 || end < 0 || inner < start || inner > end {
				t.Errorf("本文が区切りの内側に無い:\n%s", body)
			}
		})
	}
}

// SMTP が応答しなくても、保存できた時点で受付を返す（P2）。
func TestSubmit_DoesNotWaitForNotification(t *testing.T) {
	notifier := &fakeNotifier{block: make(chan struct{})}
	s := NewService(&fakeStore{}, notifier, []string{"ops@example.com"}, nil, nil)
	done := make(chan error, 1)
	go func() {
		_, err := s.Submit(context.Background(), validInput())
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("通知の完了を待って受付を返していない")
	}
	close(notifier.block)
	s.Wait()
}

// blockingUsers は DB が応答しない状態を模す。ctx が切れるまで戻らない。
type blockingUsers struct{}

func (blockingUsers) GetUserByIDContext(ctx context.Context, _ uint) (*models.User, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// 登録メールアドレスの照合（DB 参照）にも通知の期限を掛ける。DB が止まっても通知の goroutine は戻る。
func TestSubmit_UserLookupRespectsNotificationTimeout(t *testing.T) {
	notifier := &fakeNotifier{}
	s := NewService(&fakeStore{}, notifier, []string{"ops@example.com"}, blockingUsers{}, nil)
	s.notifyTimeout = 10 * time.Millisecond
	if _, err := s.Submit(context.Background(), validInput()); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	done := make(chan struct{})
	go func() { s.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("利用者の参照が通知の期限で打ち切られていない")
	}
	if !strings.Contains(notifier.body, "照合できず") {
		t.Errorf("期限切れの参照は「照合できず」になるはず: %q", notifier.body)
	}
}

// 通知が期限内に終わらなければ、受付番号と種別だけをログに残して諦める。
func TestSubmit_NotificationTimeoutIsLogged(t *testing.T) {
	logs := captureLogs(t)
	notifier := &fakeNotifier{block: make(chan struct{})}
	defer close(notifier.block)
	s := NewService(&fakeStore{}, notifier, []string{"ops@example.com"}, nil, nil)
	s.notifyTimeout = 10 * time.Millisecond
	if _, err := s.Submit(context.Background(), validInput()); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	s.Wait()
	if got := logs.String(); !strings.Contains(got, "contact inquiry notification timed out") || !strings.Contains(got, "inquiry_id=1") {
		t.Errorf("通知の打ち切りがログに無い: %q", got)
	}
}

func TestSubmit_GuestHasNoUserID(t *testing.T) {
	store := &fakeStore{}
	in := validInput()
	in.UserID = nil
	s := NewService(store, &fakeNotifier{}, []string{"ops@example.com"}, nil, nil)
	if _, err := s.Submit(context.Background(), in); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	s.Wait()
	if store.saved[0].UserID != nil {
		t.Errorf("未ログインなのに user_id が入っている: %v", *store.saved[0].UserID)
	}
}

func TestSubmit_NoRecipientsSavesWithoutMail(t *testing.T) {
	store, notifier := &fakeStore{}, &fakeNotifier{}
	s := NewService(store, notifier, nil, nil, nil)
	if _, err := s.Submit(context.Background(), validInput()); err != nil {
		t.Fatalf("通知先未設定でも保存は成功させる: %v", err)
	}
	s.Wait()
	if len(store.saved) != 1 {
		t.Fatal("保存されていない")
	}
	if notifier.calls != 0 {
		t.Errorf("通知先未設定なのにメールを送った")
	}
}

// 送信失敗のログには受付番号と種別だけを出し、入力値（エラー文に混ざったものも含む）は出さない。
func TestSubmit_MailFailureStillSucceedsAndLogsNoInput(t *testing.T) {
	logs := captureLogs(t)
	store := &fakeStore{}
	notifier := &fakeNotifier{err: errors.New("smtp rejected taro@example.com")}
	s := NewService(store, notifier, []string{"ops@example.com"}, nil, nil)
	if _, err := s.Submit(context.Background(), validInput()); err != nil {
		t.Fatalf("保存済みなのでメール失敗はエラーにしない: %v", err)
	}
	s.Wait()
	if len(store.saved) != 1 {
		t.Fatal("保存されていない")
	}
	got := logs.String()
	if !strings.Contains(got, "contact inquiry notification failed") || !strings.Contains(got, "inquiry_id=1") {
		t.Errorf("通知の失敗がログに無い: %q", got)
	}
	if strings.Contains(got, "taro@example.com") {
		t.Errorf("ログに入力値が出ている: %q", got)
	}
}

// 問い合わせ全体の上限を超えたら、保存はするが通知を止め、止めたことをログに残す（送信枠の悪用対策）。
func TestSubmit_GlobalLimitSuppressesNotification(t *testing.T) {
	logs := captureLogs(t)
	store, notifier := &fakeStore{}, &fakeNotifier{}
	s := NewService(store, notifier, []string{"ops@example.com"}, nil, func() bool { return false })
	if _, err := s.Submit(context.Background(), validInput()); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	s.Wait()
	if len(store.saved) != 1 {
		t.Fatal("上限を超えても保存はする")
	}
	if notifier.calls != 0 {
		t.Error("上限を超えたのに通知した")
	}
	if got := logs.String(); !strings.Contains(got, "contact inquiry notification suppressed") || !strings.Contains(got, "inquiry_id=1") {
		t.Errorf("通知を止めたことがログに無い: %q", got)
	}
}

func TestSubmit_StoreFailureReturnsErrorAndDoesNotMail(t *testing.T) {
	notifier := &fakeNotifier{}
	s := NewService(&fakeStore{err: errors.New("db down")}, notifier, []string{"ops@example.com"}, nil, nil)
	_, err := s.Submit(context.Background(), validInput())
	s.Wait()
	if err == nil {
		t.Fatal("保存失敗をエラーにしていない")
	}
	if notifier.calls != 0 {
		t.Error("保存できていないのに通知した")
	}
}

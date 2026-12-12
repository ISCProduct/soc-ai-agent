package contact

import (
	"context"
	"errors"
	"strings"
	"testing"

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

type fakeNotifier struct {
	calls      int
	recipients []string
	subject    string
	body       string
	err        error
}

func (f *fakeNotifier) SendSystemAlertEmail(recipients []string, subject, body string) error {
	f.calls++
	f.recipients, f.subject, f.body = recipients, subject, body
	return f.err
}

func validInput() Input {
	uid := uint(7)
	return Input{Category: models.ContactCategoryDeletion, Name: "合成 太郎", Email: "taro@example.com", Body: "データを削除してください", UserID: &uid}
}

func TestSubmit_SavesAndNotifies(t *testing.T) {
	store, notifier := &fakeStore{}, &fakeNotifier{}
	s := NewService(store, notifier, []string{"ops@example.com"})

	q, err := s.Submit(context.Background(), validInput())
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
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

func TestSubmit_GuestHasNoUserID(t *testing.T) {
	store := &fakeStore{}
	in := validInput()
	in.UserID = nil
	if _, err := NewService(store, &fakeNotifier{}, []string{"ops@example.com"}).Submit(context.Background(), in); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if store.saved[0].UserID != nil {
		t.Errorf("未ログインなのに user_id が入っている: %v", *store.saved[0].UserID)
	}
}

func TestSubmit_NoRecipientsSavesWithoutMail(t *testing.T) {
	store, notifier := &fakeStore{}, &fakeNotifier{}
	if _, err := NewService(store, notifier, nil).Submit(context.Background(), validInput()); err != nil {
		t.Fatalf("通知先未設定でも保存は成功させる: %v", err)
	}
	if len(store.saved) != 1 {
		t.Fatal("保存されていない")
	}
	if notifier.calls != 0 {
		t.Errorf("通知先未設定なのにメールを送った")
	}
}

func TestSubmit_MailFailureStillSucceeds(t *testing.T) {
	store := &fakeStore{}
	notifier := &fakeNotifier{err: errors.New("smtp down")}
	if _, err := NewService(store, notifier, []string{"ops@example.com"}).Submit(context.Background(), validInput()); err != nil {
		t.Fatalf("保存済みなのでメール失敗はエラーにしない: %v", err)
	}
	if len(store.saved) != 1 {
		t.Fatal("保存されていない")
	}
}

func TestSubmit_StoreFailureReturnsErrorAndDoesNotMail(t *testing.T) {
	notifier := &fakeNotifier{}
	_, err := NewService(&fakeStore{err: errors.New("db down")}, notifier, []string{"ops@example.com"}).Submit(context.Background(), validInput())
	if err == nil {
		t.Fatal("保存失敗をエラーにしていない")
	}
	if notifier.calls != 0 {
		t.Error("保存できていないのに通知した")
	}
}

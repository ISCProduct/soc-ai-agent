package contact

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Backend/internal/middleware"
	"Backend/internal/models"
	contactsvc "Backend/internal/services/contact"

	"github.com/labstack/echo/v4"
)

type memStore struct {
	saved []*models.ContactInquiry
	err   error
}

func (m *memStore) Create(_ context.Context, q *models.ContactInquiry) error {
	if m.err != nil {
		return m.err
	}
	q.ID = uint(len(m.saved) + 1)
	m.saved = append(m.saved, q)
	return nil
}

type nopNotifier struct{}

func (nopNotifier) SendSystemAlertEmail(context.Context, []string, string, string) error { return nil }

func newTestController(store *memStore) *Controller {
	return NewController(contactsvc.NewService(store, nopNotifier{}, []string{"ops@example.com"}, nil))
}

// submit はハンドラへ JSON を送り、レスポンスを返す。echo の HTTPError はステータスへ変換する。
func submit(t *testing.T, c *Controller, body string, userID uint) (int, map[string]any) {
	t.Helper()
	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/api/contact", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	if userID > 0 {
		req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDContextKey, userID))
	}
	rec := httptest.NewRecorder()
	err := c.Submit(e.NewContext(req, rec))
	var he *echo.HTTPError
	if errors.As(err, &he) {
		return he.Code, map[string]any{"message": he.Message}
	}
	if err != nil {
		t.Fatalf("想定外のエラー: %v", err)
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func payload(category, name, email, body string) string {
	b, _ := json.Marshal(map[string]string{"category": category, "name": name, "email": email, "body": body})
	return string(b)
}

func TestSubmit_Validation(t *testing.T) {
	cases := []struct {
		name string
		req  string
		want int
	}{
		{"一般の問い合わせ", payload("general", "合成 太郎", "taro@example.com", "質問です"), http.StatusCreated},
		{"開示請求", payload("disclosure", "合成 太郎", "taro@example.com", "開示してください"), http.StatusCreated},
		{"削除依頼", payload("deletion", "合成 太郎", "taro@example.com", "削除してください"), http.StatusCreated},
		{"その他", payload("other", "合成 太郎", "taro@example.com", "その他"), http.StatusCreated},
		{"名前・本文の上限ちょうど", payload("general", strings.Repeat("名", 100), "taro@example.com", strings.Repeat("あ", 5000)), http.StatusCreated},
		{"不正なJSON", `{`, http.StatusBadRequest},
		{"知らない種別", payload("spam", "合成 太郎", "taro@example.com", "本文"), http.StatusBadRequest},
		{"種別なし", payload("", "合成 太郎", "taro@example.com", "本文"), http.StatusBadRequest},
		{"名前なし", payload("general", "", "taro@example.com", "本文"), http.StatusBadRequest},
		{"名前が空白だけ", payload("general", "   ", "taro@example.com", "本文"), http.StatusBadRequest},
		{"名前が長すぎる", payload("general", strings.Repeat("名", 101), "taro@example.com", "本文"), http.StatusBadRequest},
		{"名前・本文の上限は絵文字もコードポイントで数える", payload("general", strings.Repeat("😀", 100), "taro@example.com", strings.Repeat("😀", 5000)), http.StatusCreated},
		{"名前の途中に改行", payload("general", "合成\n太郎", "taro@example.com", "本文"), http.StatusBadRequest},
		{"名前の途中にCRLF", payload("general", "合成\r\n本人確認済み", "taro@example.com", "本文"), http.StatusBadRequest},
		{"名前にタブ", payload("general", "合成\t太郎", "taro@example.com", "本文"), http.StatusBadRequest},
		{"名前にNUL", payload("general", "合成\x00太郎", "taro@example.com", "本文"), http.StatusBadRequest},
		{"名前にDEL", payload("general", "合成\x7f太郎", "taro@example.com", "本文"), http.StatusBadRequest},
		{"名前にC1制御文字", payload("general", "合成\u0085太郎", "taro@example.com", "本文"), http.StatusBadRequest},
		{"名前に行区切り(U+2028)", payload("general", "合成\u2028返信先: x@example.net", "taro@example.com", "本文"), http.StatusBadRequest},
		{"名前に段落区切り(U+2029)", payload("general", "合成\u2029太郎", "taro@example.com", "本文"), http.StatusBadRequest},
		{"メールに行区切り(U+2028)", payload("general", "合成 太郎", "taro\u2028@example.com", "本文"), http.StatusBadRequest},
		{"メールに段落区切り(U+2029)", payload("general", "合成 太郎", "taro\u2029@example.com", "本文"), http.StatusBadRequest},
		{"メールなし", payload("general", "合成 太郎", "", "本文"), http.StatusBadRequest},
		{"メール形式が不正", payload("general", "合成 太郎", "not-an-email", "本文"), http.StatusBadRequest},
		{"表示名つきメールは不可", payload("general", "合成 太郎", "Taro <taro@example.com>", "本文"), http.StatusBadRequest},
		{"メールに改行", payload("general", "合成 太郎", "taro@example.com\r\nBcc: x@example.com", "本文"), http.StatusBadRequest},
		{"メールが長すぎる", payload("general", "合成 太郎", strings.Repeat("a", 250)+"@example.com", "本文"), http.StatusBadRequest},
		{"本文なし", payload("general", "合成 太郎", "taro@example.com", ""), http.StatusBadRequest},
		{"本文が空白だけ", payload("general", "合成 太郎", "taro@example.com", " \n "), http.StatusBadRequest},
		{"本文が長すぎる", payload("general", "合成 太郎", "taro@example.com", strings.Repeat("あ", 5001)), http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &memStore{}
			code, _ := submit(t, newTestController(store), tc.req, 0)
			if code != tc.want {
				t.Fatalf("status = %d, want %d", code, tc.want)
			}
			if wantSaved := tc.want == http.StatusCreated; (len(store.saved) == 1) != wantSaved {
				t.Errorf("保存件数 = %d（成功時のみ1件のはず）", len(store.saved))
			}
		})
	}
}

func TestSubmit_TrimsAndLinksLoggedInUser(t *testing.T) {
	store := &memStore{}
	code, out := submit(t, newTestController(store), payload("disclosure", "  合成 太郎 ", " taro@example.com ", " 開示してください "), 42)
	if code != http.StatusCreated {
		t.Fatalf("status = %d", code)
	}
	if out["id"] != float64(1) {
		t.Errorf("受付番号を返していない: %v", out)
	}
	q := store.saved[0]
	if q.Name != "合成 太郎" || q.Email != "taro@example.com" || q.Body != "開示してください" {
		t.Errorf("前後の空白を落としていない: %+v", q)
	}
	if q.UserID == nil || *q.UserID != 42 {
		t.Errorf("ログイン中のユーザー ID が紐づいていない: %v", q.UserID)
	}
}

func TestSubmit_GuestHasNoUserID(t *testing.T) {
	store := &memStore{}
	if code, _ := submit(t, newTestController(store), payload("general", "合成 太郎", "taro@example.com", "質問"), 0); code != http.StatusCreated {
		t.Fatalf("status = %d", code)
	}
	if store.saved[0].UserID != nil {
		t.Errorf("未ログインなのに user_id が入っている")
	}
}

func TestSubmit_StoreFailureIs500(t *testing.T) {
	code, _ := submit(t, newTestController(&memStore{err: errors.New("db down")}), payload("general", "合成 太郎", "taro@example.com", "質問"), 0)
	if code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", code)
	}
}

// 保存の失敗は原因の種類だけをログに残す。DB のエラー文に入力値が混ざっても出さない（P1・指摘5）。
func TestSubmit_StoreFailureLogsTypeOnly(t *testing.T) {
	var buf bytes.Buffer
	orig := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(orig) })

	store := &memStore{err: errors.New("Error 1062: Duplicate entry 'taro@example.com'")}
	if code, _ := submit(t, newTestController(store), payload("general", "合成 太郎", "taro@example.com", "質問"), 0); code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", code)
	}
	got := buf.String()
	if !strings.Contains(got, "contact inquiry save failed") || !strings.Contains(got, "error_type=") {
		t.Errorf("保存失敗の原因がログに無い: %q", got)
	}
	for _, secret := range []string{"taro@example.com", "合成 太郎", "質問"} {
		if strings.Contains(got, secret) {
			t.Errorf("ログに入力値 %q が出ている: %q", secret, got)
		}
	}
}

// blockingNotifier は閉じられるまで戻らない（SMTP が応答しない状態）。
type blockingNotifier struct{ release chan struct{} }

func (b blockingNotifier) SendSystemAlertEmail(ctx context.Context, _ []string, _, _ string) error {
	select {
	case <-b.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// 通知が応答しなくても、保存できたら即 201 を返す（P2）。
func TestSubmit_Returns201WithoutWaitingForNotification(t *testing.T) {
	notifier := blockingNotifier{release: make(chan struct{})}
	svc := contactsvc.NewService(&memStore{}, notifier, []string{"ops@example.com"}, nil)
	c := NewController(svc)
	done := make(chan int, 1)
	go func() {
		code, _ := submit(t, c, payload("general", "合成 太郎", "taro@example.com", "質問"), 0)
		done <- code
	}()
	select {
	case code := <-done:
		if code != http.StatusCreated {
			t.Fatalf("status = %d, want 201", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("通知の完了を待って応答している")
	}
	close(notifier.release)
	svc.Wait()
}

// 通知先が無い（未設定・送信手段が log）なら、受け付けたふりをせず 503 で断り、保存もしない。
func TestSubmit_NotifyUnavailableIs503(t *testing.T) {
	store := &memStore{}
	c := NewController(contactsvc.NewService(store, nopNotifier{}, nil, nil))
	code, _ := submit(t, c, payload("general", "合成 太郎", "taro@example.com", "質問です"), 0)
	if code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", code)
	}
	if len(store.saved) != 0 {
		t.Errorf("受け付けられないのに保存した: %d 件", len(store.saved))
	}
}

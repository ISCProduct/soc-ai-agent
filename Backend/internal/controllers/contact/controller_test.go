package contact

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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

func (nopNotifier) SendSystemAlertEmail([]string, string, string) error { return nil }

func newTestController(store *memStore) *Controller {
	return NewController(contactsvc.NewService(store, nopNotifier{}, nil))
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

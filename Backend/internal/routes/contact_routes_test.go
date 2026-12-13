package routes_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	contactcontrollers "Backend/internal/controllers/contact"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/routes"
	contactsvc "Backend/internal/services/contact"

	"github.com/labstack/echo/v4"
)

type contactNopNotifier struct{}

func (contactNopNotifier) SendSystemAlertEmail(context.Context, []string, string, string) error {
	return nil
}

type contactMemStore struct{ saved []*models.ContactInquiry }

func (m *contactMemStore) Create(_ context.Context, q *models.ContactInquiry) error {
	q.ID = uint(len(m.saved) + 1)
	m.saved = append(m.saved, q)
	return nil
}

// contactEcho は本番と同じ SetupContactRoutes（任意認証・本文上限・IP 上限）で /api/contact を組む。
func contactEcho(t *testing.T, perIP int) (*echo.Echo, *contactMemStore) {
	t.Helper()
	orig := middleware.ContactRateLimiter
	middleware.ContactRateLimiter = middleware.NewRateLimiter(time.Hour, perIP)
	t.Cleanup(func() { middleware.ContactRateLimiter = orig })

	store := &contactMemStore{}
	e := echo.New()
	e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
	controller := contactcontrollers.NewController(contactsvc.NewService(store, contactNopNotifier{}, []string{"ops@example.com"}, nil))
	// 組織解決は渡さない（所属なしでも user_id を紐づける。SOCAIAGENT-895）
	routes.SetupContactRoutes(e.Group("/api"), controller, testUserSecret, stubAccessGuard{})
	return e, store
}

func uintPtr(v uint) *uint { return &v }

func postContact(e *echo.Echo, remoteAddr, token string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]string{"category": "general", "name": "合成 太郎", "email": "taro@example.com", "body": "質問です"})
	req := httptest.NewRequest(http.MethodPost, "/api/contact", strings.NewReader(string(body)))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	req.RemoteAddr = remoteAddr
	if token != "" {
		req.Header.Set("X-User-Token", token)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

// 本番と同じ経路で、ログイン中は user_id が付き、無効なトークンでも受け付けること（SOCAIAGENT-895）。
func TestContactRoutes_OptionalAuth(t *testing.T) {
	cases := []struct {
		name    string
		token   string
		wantUID *uint
	}{
		{name: "有効なトークンなら user_id を紐づける（組織解決なしでも）", token: middleware.GenerateUserToken(42, "u@example.com", testUserSecret), wantUID: uintPtr(42)},
		{name: "無効なトークンでも 401 にせず未ログインとして受け付ける", token: "not-a-jwt"},
		{name: "別の鍵で署名されたトークンは紐づけない", token: middleware.GenerateUserToken(42, "u@example.com", "another-secret")},
		{name: "トークンなしは未ログイン", token: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, store := contactEcho(t, 10)
			rec := postContact(e, "198.51.100.1:1234", tc.token)
			if rec.Code != http.StatusCreated {
				t.Fatalf("status = %d, want 201: %s", rec.Code, rec.Body.String())
			}
			got := store.saved[0].UserID
			switch {
			case tc.wantUID == nil && got != nil:
				t.Errorf("user_id = %d, want NULL", *got)
			case tc.wantUID != nil && (got == nil || *got != *tc.wantUID):
				t.Errorf("user_id = %v, want %d", got, *tc.wantUID)
			}
		})
	}
}

// IP 単位の上限を超えたら 429。IPv6 は /64 を1つの利用者として数える（端末ごとに末尾を変えて回避させない）。
func TestContactRoutes_IPRateLimit(t *testing.T) {
	cases := []struct {
		name  string
		addrs []string
		want  []int
	}{
		{
			name:  "IPv4 は同じアドレスで上限を超えたら 429",
			addrs: []string{"198.51.100.1:1", "198.51.100.1:2", "198.51.100.1:3"},
			want:  []int{http.StatusCreated, http.StatusCreated, http.StatusTooManyRequests},
		},
		{
			name:  "IPv4 の別アドレスは別に数える",
			addrs: []string{"198.51.100.1:1", "198.51.100.1:2", "198.51.100.2:1"},
			want:  []int{http.StatusCreated, http.StatusCreated, http.StatusCreated},
		},
		{
			name:  "IPv6 は同じ /64 なら末尾が違っても同じ枠",
			addrs: []string{"[2001:db8:1:2::1]:1", "[2001:db8:1:2::abcd]:1", "[2001:db8:1:2:ffff::9]:1"},
			want:  []int{http.StatusCreated, http.StatusCreated, http.StatusTooManyRequests},
		},
		{
			name:  "IPv6 の別の /64 は別に数える",
			addrs: []string{"[2001:db8:1:2::1]:1", "[2001:db8:1:2::2]:1", "[2001:db8:1:3::1]:1"},
			want:  []int{http.StatusCreated, http.StatusCreated, http.StatusCreated},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := contactEcho(t, 2)
			for i, addr := range tc.addrs {
				if rec := postContact(e, addr, ""); rec.Code != tc.want[i] {
					t.Fatalf("%d件目(%s): status = %d, want %d", i+1, addr, rec.Code, tc.want[i])
				}
			}
		})
	}
}

// IP を変えながら送られても、全体の上限を超えたら 429 にして保存しない（DB と通知を溢れさせない）。
func TestContactRoutes_GlobalRateLimit(t *testing.T) {
	e, store := contactEcho(t, 100)
	orig := middleware.ContactGlobalRateLimiter
	middleware.ContactGlobalRateLimiter = middleware.NewRateLimiter(time.Hour, 2)
	t.Cleanup(func() { middleware.ContactGlobalRateLimiter = orig })

	want := []int{http.StatusCreated, http.StatusCreated, http.StatusTooManyRequests}
	for i, addr := range []string{"198.51.100.1:1", "198.51.100.2:1", "198.51.100.3:1"} {
		if rec := postContact(e, addr, ""); rec.Code != want[i] {
			t.Fatalf("%d件目: status = %d, want %d", i+1, rec.Code, want[i])
		}
	}
	if len(store.saved) != 2 {
		t.Errorf("保存 %d 件、want 2", len(store.saved))
	}
}

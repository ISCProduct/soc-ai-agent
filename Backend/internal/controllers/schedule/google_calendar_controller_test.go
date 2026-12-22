package schedule

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Backend/internal/services/calendar"

	"github.com/labstack/echo/v4"
)

type fakeCompanyCallback struct {
	err       error
	gotState  string
	gotCode   string
	callCount int
}

func (f *fakeCompanyCallback) HandleCallback(_ context.Context, state, code string) error {
	f.callCount++
	f.gotState, f.gotCode = state, code
	return f.err
}

func callback(t *testing.T, c *GoogleCalendarController, query string) string {
	t.Helper()
	t.Setenv("APP_URL", "https://app.example.test")
	e := echo.New()
	rec := httptest.NewRecorder()
	ctx := e.NewContext(httptest.NewRequest(http.MethodGet, "/api/google-calendar/callback?"+query, nil), rec)
	if err := c.ConnectCallback(ctx); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d", rec.Code)
	}
	return rec.Header().Get("Location")
}

// 企業の面接官の連携（SOCAIAGENT-923）は、学生と同じコールバックに来て、state で企業側へ振り分けられる。
func TestConnectCallback_企業のstateは企業の設定画面へ戻す(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{name: "成功", want: "/company-portal/settings?calendar_connected=google"},
		{name: "state不正", err: calendar.ErrInvalidState, want: "/company-portal/settings?calendar_error=auth_failed"},
		{name: "拒否", err: calendar.ErrAuthDenied, want: "/company-portal/settings?calendar_error=denied"},
		{name: "権限不足", err: calendar.ErrScopeMissing, want: "/company-portal/settings?calendar_error=scope_missing"},
		{name: "その他", err: context.DeadlineExceeded, want: "/company-portal/settings?calendar_error=save_failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeCompanyCallback{err: tc.err}
			c := NewGoogleCalendarController(nil)
			c.SetCompanyCallback(fake)
			loc := callback(t, c, "state=company%3A7%7Cn%7C1.sig&code=abc")
			if !strings.HasSuffix(loc, tc.want) {
				t.Fatalf("Location = %q, want suffix %q", loc, tc.want)
			}
			if fake.gotState != "company:7|n|1.sig" || fake.gotCode != "abc" {
				t.Fatalf("渡した state/code が違う: %q %q", fake.gotState, fake.gotCode)
			}
		})
	}
}

func TestConnectCallback_学生のstateは企業側へ渡さない(t *testing.T) {
	fake := &fakeCompanyCallback{}
	c := NewGoogleCalendarController(nil)
	c.SetCompanyCallback(fake)
	loc := callback(t, c, "state=bogus&code=abc")
	if !strings.HasSuffix(loc, "/profile?calendar_error=auth_failed") || fake.callCount != 0 {
		t.Fatalf("Location = %q, 企業側の呼び出し %d 回", loc, fake.callCount)
	}
}

func TestConnectCallback_企業側が未設定なら利用不可で戻す(t *testing.T) {
	loc := callback(t, NewGoogleCalendarController(nil), "state=company%3A7&code=abc")
	if !strings.HasSuffix(loc, "/company-portal/settings?calendar_error=unavailable") {
		t.Fatalf("Location = %q", loc)
	}
}

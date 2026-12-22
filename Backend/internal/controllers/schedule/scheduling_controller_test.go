package schedule

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Backend/internal/middleware"
	"Backend/internal/services/calendar"
	"Backend/internal/services/shared"

	"github.com/labstack/echo/v4"
)

type fakeScheduling struct {
	err        error
	gotCompany uint
	gotUser    uint
	gotToken   string
	gotSlot    uint
}

func (f *fakeScheduling) Create(_ context.Context, companyID, requesterID, _ uint, _ calendar.CreateInput) (*calendar.RequestView, error) {
	f.gotCompany, f.gotUser = companyID, requesterID
	return &calendar.RequestView{ID: 1}, f.err
}
func (f *fakeScheduling) Latest(context.Context, uint, uint) (*calendar.RequestView, error) {
	return nil, f.err
}
func (f *fakeScheduling) Interviewers(context.Context, uint) ([]calendar.InterviewerOption, error) {
	return nil, f.err
}
func (f *fakeScheduling) Hours(context.Context, uint) (*calendar.HoursSetting, error) {
	return nil, f.err
}
func (f *fakeScheduling) SaveHours(context.Context, uint, calendar.HoursSetting) (*calendar.HoursSetting, error) {
	return &calendar.HoursSetting{}, f.err
}
func (f *fakeScheduling) ForStudent(_ context.Context, userID uint, token string) (*calendar.StudentView, error) {
	f.gotUser, f.gotToken = userID, token
	return &calendar.StudentView{}, f.err
}
func (f *fakeScheduling) Confirm(_ context.Context, userID uint, token string, slotID uint) (*calendar.StudentView, error) {
	f.gotUser, f.gotToken, f.gotSlot = userID, token, slotID
	return &calendar.StudentView{}, f.err
}

// status はハンドラを呼び、返したエラーを HTTP の状態コードにする。
func status(t *testing.T, h echo.HandlerFunc, req *http.Request, params ...string) int {
	t.Helper()
	e := echo.New()
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	var names, values []string
	for i := 0; i+1 < len(params); i += 2 {
		names, values = append(names, params[i]), append(values, params[i+1])
	}
	c.SetParamNames(names...)
	c.SetParamValues(values...)
	err := h(c)
	if err == nil {
		return rec.Code
	}
	var he *echo.HTTPError
	if errors.As(err, &he) {
		return he.Code
	}
	t.Fatalf("想定外のエラー: %v", err)
	return 0
}

func companyReq(method, body, role string) *http.Request {
	r := httptest.NewRequest(method, "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	ctx := context.WithValue(r.Context(), middleware.CompanyIDContextKey, uint(1))
	ctx = context.WithValue(ctx, middleware.CompanyUserIDContextKey, uint(7))
	ctx = context.WithValue(ctx, middleware.CompanyUserRoleContextKey, role)
	return r.WithContext(ctx)
}

func studentReq(body string, userID uint) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return r.WithContext(context.WithValue(r.Context(), middleware.UserIDContextKey, userID))
}

func TestSchedulingController_作成はownerだけでJWTの企業と本人を使う(t *testing.T) {
	f := &fakeScheduling{}
	c := NewSchedulingController(f)
	body := `{"stage":"first","duration_min":60,"window_from":"2027-01-04T00:00:00+09:00","window_to":"2027-01-05T00:00:00+09:00","company_id":99}`
	if got := status(t, c.Create, companyReq(http.MethodPost, body, "member"), "id", "100"); got != http.StatusForbidden {
		t.Fatalf("member: %d", got)
	}
	if got := status(t, c.Create, companyReq(http.MethodPost, body, "owner"), "id", "100"); got != http.StatusCreated {
		t.Fatalf("owner: %d", got)
	}
	if f.gotCompany != 1 || f.gotUser != 7 {
		t.Fatalf("企業・面接官は JWT 由来: %d %d", f.gotCompany, f.gotUser)
	}
	if got := status(t, c.SaveHours, companyReq(http.MethodPatch, `{}`, "member")); got != http.StatusForbidden {
		t.Fatalf("時間帯の変更も owner のみ: %d", got)
	}
}

func TestSchedulingController_エラーの写し方(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{shared.ErrForbidden, http.StatusForbidden},
		{calendar.ErrSchedulingNotFound, http.StatusNotFound},
		{fmt.Errorf("%w: x", calendar.ErrSchedulingInvalid), http.StatusUnprocessableEntity},
		{fmt.Errorf("%w: x", calendar.ErrSlotTaken), http.StatusConflict},
		{fmt.Errorf("%w: x", calendar.ErrSchedulingClosed), http.StatusConflict},
		{fmt.Errorf("%w: x", calendar.ErrCalendarUnavailable), http.StatusBadGateway},
		{calendar.ErrNotConfigured, http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		f := &fakeScheduling{err: tc.err}
		c := NewSchedulingController(f)
		if got := status(t, c.Confirm, studentReq(`{"slot_id":3}`, 500), "token", "tok"); got != tc.want {
			t.Errorf("%v: %d, want %d", tc.err, got, tc.want)
		}
	}
}

func TestSchedulingController_学生は本人のセッションで確定する(t *testing.T) {
	f := &fakeScheduling{}
	c := NewSchedulingController(f)
	if got := status(t, c.Confirm, studentReq(`{"slot_id":3}`, 0), "token", "tok"); got != http.StatusUnauthorized {
		t.Fatalf("未ログイン: %d", got)
	}
	if got := status(t, c.Confirm, studentReq(`{}`, 500), "token", "tok"); got != http.StatusBadRequest {
		t.Fatalf("slot_id なし: %d", got)
	}
	if got := status(t, c.Confirm, studentReq(`{"slot_id":3}`, 500), "token", "tok"); got != http.StatusOK {
		t.Fatalf("確定: %d", got)
	}
	if f.gotUser != 500 || f.gotToken != "tok" || f.gotSlot != 3 {
		t.Fatalf("渡した値が違う: %+v", f)
	}
}

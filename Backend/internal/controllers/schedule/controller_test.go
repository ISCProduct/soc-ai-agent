package schedule_test

// ScheduleControllerのHTTPハンドラーテスト (Issue #422)
//
// 実行: cd Backend && go test ./internal/controllers/schedule/... -run Schedule -v
//
// #983: 認証済みユーザーIDはuser_idクエリパラメータではなくリクエストコンテキスト
// (EchoUserAuthが設定するmiddleware.UserIDContextKey)から取得するため、
// 各テストはwithUserIDでコンテキストにユーザーIDを注入する。

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"Backend/internal/controllers/mocks"
	schedulecontrollers "Backend/internal/controllers/schedule"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/services/shared"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
)

func newScheduleController(svc *mocks.ScheduleServiceMock) *schedulecontrollers.ScheduleController {
	return schedulecontrollers.NewScheduleController(svc)
}

// ---- List ----

func TestScheduleController_List_ServiceError(t *testing.T) {
	svc := &mocks.ScheduleServiceMock{}
	svc.On("List", uint(1)).Return(nil, errors.New("db error"))

	req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/schedule", nil), 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newScheduleController(svc).List, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	svc.AssertExpectations(t)
}

func TestScheduleController_List_Success(t *testing.T) {
	svc := &mocks.ScheduleServiceMock{}
	events := []models.ScheduleEvent{{UserID: 1, CompanyName: "Test Co"}}
	svc.On("List", uint(1)).Return(events, nil)

	req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/schedule", nil), 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newScheduleController(svc).List, testsupport.NewCtx(req, rec), http.StatusOK)
	svc.AssertExpectations(t)
}

// ---- Create ----

func TestScheduleController_Create_InvalidBody(t *testing.T) {
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodPost, "/api/schedule", bytes.NewBufferString("not-json")), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, schedulecontrollers.NewScheduleController(nil).Create, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestScheduleController_Create_InvalidScheduledAt(t *testing.T) {
	body, _ := json.Marshal(map[string]string{
		"company_name": "Test Co",
		"scheduled_at": "not-a-date",
	})
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodPost, "/api/schedule", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, schedulecontrollers.NewScheduleController(nil).Create, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestScheduleController_Create_ServiceError(t *testing.T) {
	svc := &mocks.ScheduleServiceMock{}
	scheduledAt, _ := time.Parse(time.RFC3339, "2025-01-01T10:00:00Z")
	svc.On("Create", uint(1), "Test Co", "書類選考", "面接", scheduledAt, "").
		Return(nil, errors.New("company_name is required"))

	body, _ := json.Marshal(map[string]string{
		"company_name": "Test Co",
		"stage":        "書類選考",
		"title":        "面接",
		"scheduled_at": "2025-01-01T10:00:00Z",
	})
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodPost, "/api/schedule", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newScheduleController(svc).Create, testsupport.NewCtx(req, rec), http.StatusBadRequest)
	svc.AssertExpectations(t)
}

func TestScheduleController_Create_Success(t *testing.T) {
	svc := &mocks.ScheduleServiceMock{}
	scheduledAt, _ := time.Parse(time.RFC3339, "2025-01-01T10:00:00Z")
	event := &models.ScheduleEvent{UserID: 1, CompanyName: "Test Co"}
	svc.On("Create", uint(1), "Test Co", "書類選考", "面接", scheduledAt, "").
		Return(event, nil)

	body, _ := json.Marshal(map[string]string{
		"company_name": "Test Co",
		"stage":        "書類選考",
		"title":        "面接",
		"scheduled_at": "2025-01-01T10:00:00Z",
	})
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodPost, "/api/schedule", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newScheduleController(svc).Create, testsupport.NewCtx(req, rec), http.StatusCreated)
	svc.AssertExpectations(t)
}

// ---- Get ----

func TestScheduleController_Get_InvalidID(t *testing.T) {
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/schedule/abc", nil), 1)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("abc")
	testsupport.AssertStatus(t, schedulecontrollers.NewScheduleController(nil).Get, ctx, http.StatusBadRequest)
}

func TestScheduleController_Get_Forbidden(t *testing.T) {
	svc := &mocks.ScheduleServiceMock{}
	svc.On("Get", uint(1), uint(1)).Return(nil, shared.ErrForbidden)

	req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/schedule/1", nil), 1)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newScheduleController(svc).Get, ctx, http.StatusForbidden)
	svc.AssertExpectations(t)
}

func TestScheduleController_Get_NotFound(t *testing.T) {
	svc := &mocks.ScheduleServiceMock{}
	svc.On("Get", uint(1), uint(1)).Return(nil, gorm.ErrRecordNotFound)

	req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/schedule/1", nil), 1)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newScheduleController(svc).Get, ctx, http.StatusNotFound)
	svc.AssertExpectations(t)
}

func TestScheduleController_Get_Success(t *testing.T) {
	svc := &mocks.ScheduleServiceMock{}
	event := &models.ScheduleEvent{UserID: 1, CompanyName: "Test Co"}
	svc.On("Get", uint(1), uint(1)).Return(event, nil)

	req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/schedule/1", nil), 1)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newScheduleController(svc).Get, ctx, http.StatusOK)
	svc.AssertExpectations(t)
}

// ---- Update ----

func TestScheduleController_Update_InvalidID(t *testing.T) {
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodPut, "/api/schedule/abc", nil), 1)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("abc")
	testsupport.AssertStatus(t, schedulecontrollers.NewScheduleController(nil).Update, ctx, http.StatusBadRequest)
}

func TestScheduleController_Update_InvalidBody(t *testing.T) {
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodPut, "/api/schedule/1", bytes.NewBufferString("not-json")), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, schedulecontrollers.NewScheduleController(nil).Update, ctx, http.StatusBadRequest)
}

func TestScheduleController_Update_InvalidScheduledAt(t *testing.T) {
	body, _ := json.Marshal(map[string]string{
		"scheduled_at": "not-a-date",
	})
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodPut, "/api/schedule/1", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, schedulecontrollers.NewScheduleController(nil).Update, ctx, http.StatusBadRequest)
}

func TestScheduleController_Update_Forbidden(t *testing.T) {
	svc := &mocks.ScheduleServiceMock{}
	scheduledAt, _ := time.Parse(time.RFC3339, "2025-01-01T10:00:00Z")
	svc.On("Update", uint(1), uint(1), "Test Co", "", "", scheduledAt, "").
		Return(nil, shared.ErrForbidden)

	body, _ := json.Marshal(map[string]string{
		"company_name": "Test Co",
		"scheduled_at": "2025-01-01T10:00:00Z",
	})
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodPut, "/api/schedule/1", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newScheduleController(svc).Update, ctx, http.StatusForbidden)
	svc.AssertExpectations(t)
}

func TestScheduleController_Update_NotFound(t *testing.T) {
	svc := &mocks.ScheduleServiceMock{}
	scheduledAt, _ := time.Parse(time.RFC3339, "2025-01-01T10:00:00Z")
	svc.On("Update", uint(1), uint(99), "Test Co", "", "", scheduledAt, "").
		Return(nil, gorm.ErrRecordNotFound)

	body, _ := json.Marshal(map[string]string{
		"company_name": "Test Co",
		"scheduled_at": "2025-01-01T10:00:00Z",
	})
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodPut, "/api/schedule/99", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("99")
	testsupport.AssertStatus(t, newScheduleController(svc).Update, ctx, http.StatusNotFound)
	svc.AssertExpectations(t)
}

func TestScheduleController_Update_Success(t *testing.T) {
	svc := &mocks.ScheduleServiceMock{}
	scheduledAt, _ := time.Parse(time.RFC3339, "2025-01-01T10:00:00Z")
	event := &models.ScheduleEvent{UserID: 1, CompanyName: "Test Co"}
	svc.On("Update", uint(1), uint(1), "Test Co", "", "", scheduledAt, "").
		Return(event, nil)

	body, _ := json.Marshal(map[string]string{
		"company_name": "Test Co",
		"scheduled_at": "2025-01-01T10:00:00Z",
	})
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodPut, "/api/schedule/1", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newScheduleController(svc).Update, ctx, http.StatusOK)
	svc.AssertExpectations(t)
}

// ---- Delete ----

func TestScheduleController_Delete_Forbidden(t *testing.T) {
	svc := &mocks.ScheduleServiceMock{}
	svc.On("Delete", uint(1), uint(1)).Return(shared.ErrForbidden)

	req := testsupport.WithUserID(httptest.NewRequest(http.MethodDelete, "/api/schedule/1", nil), 1)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newScheduleController(svc).Delete, ctx, http.StatusForbidden)
	svc.AssertExpectations(t)
}

func TestScheduleController_Delete_NotFound(t *testing.T) {
	svc := &mocks.ScheduleServiceMock{}
	svc.On("Delete", uint(1), uint(1)).Return(gorm.ErrRecordNotFound)

	req := testsupport.WithUserID(httptest.NewRequest(http.MethodDelete, "/api/schedule/1", nil), 1)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newScheduleController(svc).Delete, ctx, http.StatusNotFound)
	svc.AssertExpectations(t)
}

func TestScheduleController_Delete_Success(t *testing.T) {
	svc := &mocks.ScheduleServiceMock{}
	svc.On("Delete", uint(1), uint(1)).Return(nil)

	req := testsupport.WithUserID(httptest.NewRequest(http.MethodDelete, "/api/schedule/1", nil), 1)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newScheduleController(svc).Delete, ctx, http.StatusNoContent)
	svc.AssertExpectations(t)
}

// ---- ExportICS ----

func TestScheduleController_ExportICS_ServiceError(t *testing.T) {
	svc := &mocks.ScheduleServiceMock{}
	svc.On("ExportICS", uint(1)).Return("", errors.New("db error"))

	req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/schedule/export/ics", nil), 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newScheduleController(svc).ExportICS, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	svc.AssertExpectations(t)
}

func TestScheduleController_ExportICS_Success(t *testing.T) {
	svc := &mocks.ScheduleServiceMock{}
	svc.On("ExportICS", uint(1)).Return("BEGIN:VCALENDAR\nEND:VCALENDAR", nil)

	req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/schedule/export/ics", nil), 1)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	err := newScheduleController(svc).ExportICS(ctx)
	if err != nil {
		testsupport.Echo.HTTPErrorHandler(err, ctx)
	}
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Header().Get("Content-Type"), "text/calendar")
	svc.AssertExpectations(t)
}

// TestScheduleController_OpErrors は、予定の取得・更新・削除のエラーの写し方を見る（SOCAIAGENT-776）。
// 403 他人の予定／404 存在しない／500 DB 障害など（本文に DB の文言を出さない）。
func TestScheduleController_OpErrors(t *testing.T) {
	dbDown := errors.New("dial tcp 10.0.0.1:3306: connection refused")
	cases := []struct {
		name       string
		err        error
		wantStatus int
	}{
		{name: "他人の予定は403", err: shared.ErrForbidden, wantStatus: http.StatusForbidden},
		{name: "存在しないは404", err: gorm.ErrRecordNotFound, wantStatus: http.StatusNotFound},
		{name: "DB障害は500", err: dbDown, wantStatus: http.StatusInternalServerError},
	}
	targets := []struct {
		name   string
		method string
		body   string
		run    func(svc *mocks.ScheduleServiceMock, err error) func(echo.Context) error
	}{
		{name: "Get", method: http.MethodGet, run: func(svc *mocks.ScheduleServiceMock, err error) func(echo.Context) error {
			svc.On("Get", uint(1), uint(1)).Return(nil, err)
			return newScheduleController(svc).Get
		}},
		{name: "Update", method: http.MethodPut, body: `{"company_name":"Test Co"}`, run: func(svc *mocks.ScheduleServiceMock, err error) func(echo.Context) error {
			svc.On("Update", uint(1), uint(1), "Test Co", "", "", time.Time{}, "").Return(nil, err)
			return newScheduleController(svc).Update
		}},
		{name: "Delete", method: http.MethodDelete, run: func(svc *mocks.ScheduleServiceMock, err error) func(echo.Context) error {
			svc.On("Delete", uint(1), uint(1)).Return(err)
			return newScheduleController(svc).Delete
		}},
	}
	for _, tg := range targets {
		for _, tc := range cases {
			t.Run(tg.name+"/"+tc.name, func(t *testing.T) {
				svc := &mocks.ScheduleServiceMock{}
				handler := tg.run(svc, tc.err)
				var req *http.Request
				if tg.body == "" {
					req = httptest.NewRequest(tg.method, "/api/schedule/1", nil)
				} else {
					req = httptest.NewRequest(tg.method, "/api/schedule/1", bytes.NewBufferString(tg.body))
					req.Header.Set("Content-Type", "application/json")
				}
				req = testsupport.WithUserID(req, 1)
				rec := httptest.NewRecorder()
				ctx := testsupport.NewCtx(req, rec)
				ctx.SetParamNames("id")
				ctx.SetParamValues("1")
				testsupport.AssertStatus(t, handler, ctx, tc.wantStatus)
				assert.NotContains(t, rec.Body.String(), "dial tcp")
			})
		}
	}
}

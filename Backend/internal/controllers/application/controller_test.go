package application_test

// ApplicationControllerのHTTPハンドラーテスト
//
// 実行: cd Backend && go test ./internal/controllers/application/... -run Application -v

import (
	"Backend/internal/models"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	applicationcontrollers "Backend/internal/controllers/application"
	"Backend/internal/controllers/httpapi"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/middleware"
	"Backend/internal/services/shared"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// apiErrorCode はハンドラーの戻り値エラーから echo.HTTPError -> middleware.APIError の
// code フィールドを取り出すテストヘルパー（本番の CustomHTTPErrorHandler を経由せず直接検証する）。
func apiErrorCode(t *testing.T, err error) string {
	t.Helper()
	require.Error(t, err)
	var he *echo.HTTPError
	require.ErrorAs(t, err, &he)
	apiErr, ok := he.Message.(middleware.APIError)
	require.True(t, ok, "expected middleware.APIError, got %T", he.Message)
	return apiErr.Code
}

func newApplicationController(svc *mocks.ApplicationServiceMock) *applicationcontrollers.ApplicationController {
	return applicationcontrollers.NewApplicationController(svc)
}

func uintPtr(v uint) *uint { return &v }

// ---- Apply ----

func TestApplicationController_Apply_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/applications", bytes.NewBufferString(`{"company_id":1,"match_id":1}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, applicationcontrollers.NewApplicationController(nil).Apply, testsupport.NewCtx(req, rec), http.StatusUnauthorized)
}

func TestApplicationController_Apply_InvalidBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/applications", bytes.NewBufferString("invalid json"))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, applicationcontrollers.NewApplicationController(nil).Apply, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestApplicationController_Apply_MissingFields(t *testing.T) {
	tests := []struct {
		name string
		body map[string]any
	}{
		{"company_id=0", map[string]any{"company_id": 0, "match_id": 1}},
		{"match_id=0", map[string]any{"company_id": 1, "match_id": 0}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			body, _ := json.Marshal(tc.body)
			req := httptest.NewRequest(http.MethodPost, "/api/applications", bytes.NewBuffer(body))
			req.Header.Set("Content-Type", "application/json")
			req = testsupport.WithUserID(req, 1)
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, applicationcontrollers.NewApplicationController(nil).Apply, testsupport.NewCtx(req, rec), http.StatusBadRequest)
		})
	}
}

func TestApplicationController_Apply_ServiceError(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	// 入力の誤り（match と企業の食い違い）は 400。DB 障害の 500 は db_failure_test.go（SOCAIAGENT-967）
	svc.On("Apply", uint(1), uint(2), uint(3)).Return(nil, shared.ErrMatchCompanyMismatch)

	body, _ := json.Marshal(map[string]any{"user_id": 999, "company_id": 2, "match_id": 3})
	req := httptest.NewRequest(http.MethodPost, "/api/applications", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(svc).Apply, testsupport.NewCtx(req, rec), http.StatusBadRequest)
	svc.AssertExpectations(t)
}

func TestApplicationController_Apply_Success(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	now := time.Now()
	app := &models.UserApplicationStatus{UserID: 1, CompanyID: 2, MatchID: 3, Status: "applied", AppliedAt: &now}
	svc.On("Apply", uint(1), uint(2), uint(3)).Return(app, nil)

	// body の user_id は無視され、認証ユーザーIDが使われる
	body, _ := json.Marshal(map[string]any{"user_id": 999, "company_id": 2, "match_id": 3})
	req := httptest.NewRequest(http.MethodPost, "/api/applications", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(svc).Apply, testsupport.NewCtx(req, rec), http.StatusCreated)

	var resp map[string]any
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	assert.Equal(t, "applied", resp["status"])
	svc.AssertExpectations(t)
}

// ---- UpdateStatus ----

func TestApplicationController_UpdateStatus_Unauthorized(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"status": "interview"})
	req := httptest.NewRequest(http.MethodPut, "/api/applications/1", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	testsupport.AssertStatus(t, applicationcontrollers.NewApplicationController(nil).UpdateStatus, c, http.StatusUnauthorized)
}

func TestApplicationController_UpdateStatus_InvalidID(t *testing.T) {
	tests := []struct{ name, id string }{
		{"non-numeric", "abc"},
		{"zero", "0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/api/applications/"+tc.id, nil)
			req = testsupport.WithUserID(req, 1)
			rec := httptest.NewRecorder()
			c := testsupport.NewCtx(req, rec)
			c.SetParamNames("id")
			c.SetParamValues(tc.id)
			testsupport.AssertStatus(t, applicationcontrollers.NewApplicationController(nil).UpdateStatus, c, http.StatusBadRequest)
		})
	}
}

func TestApplicationController_UpdateStatus_MissingFields(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"status": ""})
	req := httptest.NewRequest(http.MethodPut, "/api/applications/1", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	testsupport.AssertStatus(t, applicationcontrollers.NewApplicationController(nil).UpdateStatus, c, http.StatusBadRequest)
}

func TestApplicationController_UpdateStatus_Success(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	app := &models.UserApplicationStatus{Status: "interview_in_progress", Notes: "通過"}
	svc.On("UpdateStatus", uint(1), uint(1), "interview_in_progress", (*string)(nil), false).Return(app, nil)

	body, _ := json.Marshal(map[string]any{"user_id": 999, "status": "interview_in_progress", "notes": "通過"})
	req := httptest.NewRequest(http.MethodPut, "/api/applications/1", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	testsupport.AssertStatus(t, newApplicationController(svc).UpdateStatus, c, http.StatusOK)

	var resp map[string]any
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	assert.Equal(t, "interview_in_progress", resp["status"])
	svc.AssertExpectations(t)
}

func TestApplicationController_UpdateStatus_InvalidTransitionConflict(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	svc.On("UpdateStatus", uint(1), uint(1), "accepted", (*string)(nil), false).
		Return(nil, errors.New("invalid_status_transition: applied から accepted への遷移は許可されていません"))

	body, _ := json.Marshal(map[string]any{"status": "accepted"})
	req := httptest.NewRequest(http.MethodPut, "/api/applications/1", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	testsupport.AssertStatus(t, newApplicationController(svc).UpdateStatus, c, http.StatusConflict)
	svc.AssertExpectations(t)
}

func TestApplicationController_UpdateStatus_ClosedConflict(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	svc.On("UpdateStatus", uint(1), uint(1), "applied", (*string)(nil), false).
		Return(nil, errors.New("application_already_closed: ステータス accepted は終了状態のため更新できません"))

	body, _ := json.Marshal(map[string]any{"status": "applied"})
	req := httptest.NewRequest(http.MethodPut, "/api/applications/1", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	testsupport.AssertStatus(t, newApplicationController(svc).UpdateStatus, c, http.StatusConflict)
	svc.AssertExpectations(t)
}

func TestApplicationController_UpdateStatus_IgnoresClientIsAdmin(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	app := &models.UserApplicationStatus{Status: "document_screening", Notes: "書類選考開始"}
	// is_admin=true を送ってもサービスには false が渡る
	svc.On("UpdateStatus", uint(1), uint(1), "document_screening", (*string)(nil), false).Return(app, nil)

	body, _ := json.Marshal(map[string]any{"user_id": 1, "status": "document_screening", "notes": "書類選考開始", "is_admin": true})
	req := httptest.NewRequest(http.MethodPut, "/api/applications/1", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	testsupport.AssertStatus(t, newApplicationController(svc).UpdateStatus, c, http.StatusOK)
	svc.AssertExpectations(t)
}

// ---- AdminUpdateStatus ----

func TestApplicationController_AdminUpdateStatus_Success(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	app := &models.UserApplicationStatus{Status: "document_screening"}
	// 管理者ルートは isAdmin=true 固定、userID は所有権チェック対象外のため 0 を渡す
	svc.On("UpdateStatus", uint(1), uint(0), "document_screening", mock.Anything, true).Return(app, nil)
	svc.On("OwnerSchoolID", uint(1)).Return(uintPtr(5), nil)

	body, _ := json.Marshal(map[string]any{"status": "document_screening", "notes": "書類選考開始"})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPatch, "/api/admin/applications/1/status", bytes.NewBuffer(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	ctrl := newApplicationController(svc)
	ctrl.SetSchoolAccess(testsupport.NewRestrictedSchoolService(1, 5))
	testsupport.AssertStatus(t, ctrl.AdminUpdateStatus, c, http.StatusOK)

	var resp map[string]any
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	assert.Equal(t, "document_screening", resp["status"])
	svc.AssertExpectations(t)
}

// TestApplicationController_AdminUpdateStatus_OtherSchoolDenied は担当校を持つ管理者(先生)が
// 他校の生徒の選考ステータスを書き換えられないことを検証する(#1157)。
func TestApplicationController_AdminUpdateStatus_OtherSchoolDenied(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	svc.On("OwnerSchoolID", uint(1)).Return(uintPtr(9), nil)

	body, _ := json.Marshal(map[string]any{"status": "document_screening"})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPatch, "/api/admin/applications/1/status", bytes.NewBuffer(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	ctrl := newApplicationController(svc)
	ctrl.SetSchoolAccess(testsupport.NewRestrictedSchoolService(1, 5))
	testsupport.AssertStatus(t, ctrl.AdminUpdateStatus, c, http.StatusForbidden)
	svc.AssertNotCalled(t, "UpdateStatus", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// TestApplicationController_AdminUpdateStatus_SchoolAccessNotConfigured は
// SchoolService 未注入(DI漏れ)のとき fail-closed になることを検証する(#1157)。
func TestApplicationController_AdminUpdateStatus_SchoolAccessNotConfigured(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	svc.On("OwnerSchoolID", uint(1)).Return(uintPtr(5), nil)

	body, _ := json.Marshal(map[string]any{"status": "document_screening"})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPatch, "/api/admin/applications/1/status", bytes.NewBuffer(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	testsupport.AssertStatus(t, newApplicationController(svc).AdminUpdateStatus, c, http.StatusInternalServerError)
	svc.AssertNotCalled(t, "UpdateStatus", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func TestApplicationController_AdminUpdateStatus_MissingStatus(t *testing.T) {
	req := httptest.NewRequest(http.MethodPatch, "/api/admin/applications/1/status", bytes.NewBufferString(`{}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	testsupport.AssertStatus(t, applicationcontrollers.NewApplicationController(nil).AdminUpdateStatus, c, http.StatusBadRequest)
}

func TestApplicationController_AdminUpdateStatus_ClosedConflict_HasCode(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	svc.On("UpdateStatus", uint(1), uint(0), "document_screening", mock.Anything, true).
		Return(nil, errors.New("application_already_closed: ステータス accepted は終了状態のため更新できません"))
	svc.On("OwnerSchoolID", uint(1)).Return(uintPtr(5), nil)

	body, _ := json.Marshal(map[string]any{"status": "document_screening"})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPatch, "/api/admin/applications/1/status", bytes.NewBuffer(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")

	ctrl := newApplicationController(svc)
	ctrl.SetSchoolAccess(testsupport.NewRestrictedSchoolService(1, 5))
	err := ctrl.AdminUpdateStatus(c)
	var he *echo.HTTPError
	require.ErrorAs(t, err, &he)
	assert.Equal(t, http.StatusConflict, he.Code)
	assert.Equal(t, "application_already_closed", apiErrorCode(t, err))
	svc.AssertExpectations(t)
}

func TestApplicationController_AdminUpdateStatus_InvalidTransition_HasCode(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	svc.On("UpdateStatus", uint(1), uint(0), "accepted", mock.Anything, true).
		Return(nil, errors.New("invalid_status_transition: applied から accepted への遷移は許可されていません"))
	svc.On("OwnerSchoolID", uint(1)).Return(uintPtr(5), nil)

	body, _ := json.Marshal(map[string]any{"status": "accepted"})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPatch, "/api/admin/applications/1/status", bytes.NewBuffer(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")

	ctrl := newApplicationController(svc)
	ctrl.SetSchoolAccess(testsupport.NewRestrictedSchoolService(1, 5))
	err := ctrl.AdminUpdateStatus(c)
	var he *echo.HTTPError
	require.ErrorAs(t, err, &he)
	assert.Equal(t, http.StatusConflict, he.Code)
	assert.Equal(t, "invalid_status_transition", apiErrorCode(t, err))
	svc.AssertExpectations(t)
}

// ---- Withdraw ----

func TestApplicationController_Withdraw_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/applications/1/withdraw", nil)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	testsupport.AssertStatus(t, applicationcontrollers.NewApplicationController(nil).Withdraw, c, http.StatusUnauthorized)
}

func TestApplicationController_Withdraw_Success(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	app := &models.UserApplicationStatus{Status: "withdrawn"}
	svc.On("Withdraw", uint(1), uint(1), false).Return(app, nil)

	req := httptest.NewRequest(http.MethodPost, "/api/applications/1/withdraw", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	testsupport.AssertStatus(t, newApplicationController(svc).Withdraw, c, http.StatusOK)

	var resp map[string]any
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	assert.Equal(t, "withdrawn", resp["status"])
	svc.AssertExpectations(t)
}

func TestApplicationController_Withdraw_ClosedConflict_HasCode(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	svc.On("Withdraw", uint(1), uint(1), false).
		Return(nil, errors.New("application_already_closed: ステータス accepted は終了状態のため更新できません"))

	req := httptest.NewRequest(http.MethodPost, "/api/applications/1/withdraw", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")

	err := newApplicationController(svc).Withdraw(c)
	var he *echo.HTTPError
	require.ErrorAs(t, err, &he)
	assert.Equal(t, http.StatusConflict, he.Code)
	assert.Equal(t, "application_already_closed", apiErrorCode(t, err))
	svc.AssertExpectations(t)
}

// ---- Accept ----

func TestApplicationController_Accept_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/applications/1/accept", nil)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	testsupport.AssertStatus(t, applicationcontrollers.NewApplicationController(nil).Accept, c, http.StatusUnauthorized)
}

func TestApplicationController_Accept_Success(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	app := &models.UserApplicationStatus{Status: "accepted"}
	svc.On("Accept", uint(1), uint(1), false).Return(app, nil)

	req := httptest.NewRequest(http.MethodPost, "/api/applications/1/accept", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	testsupport.AssertStatus(t, newApplicationController(svc).Accept, c, http.StatusOK)

	var resp map[string]any
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	assert.Equal(t, "accepted", resp["status"])
	svc.AssertExpectations(t)
}

func TestApplicationController_Accept_NotOffered_HasCode(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	svc.On("Accept", uint(1), uint(1), false).
		Return(nil, errors.New("application_not_offered: 内定状態でないため承諾できません（現在: applied）"))

	req := httptest.NewRequest(http.MethodPost, "/api/applications/1/accept", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")

	err := newApplicationController(svc).Accept(c)
	var he *echo.HTTPError
	require.ErrorAs(t, err, &he)
	assert.Equal(t, http.StatusConflict, he.Code)
	assert.Equal(t, "application_not_offered", apiErrorCode(t, err))
	svc.AssertExpectations(t)
}

func TestApplicationController_Withdraw_Forbidden_HasCode(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	svc.On("Withdraw", uint(1), uint(1), false).
		Return(nil, errors.New("forbidden: 権限がありません"))

	req := httptest.NewRequest(http.MethodPost, "/api/applications/1/withdraw", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")

	err := newApplicationController(svc).Withdraw(c)
	var he *echo.HTTPError
	require.ErrorAs(t, err, &he)
	assert.Equal(t, http.StatusForbidden, he.Code)
	assert.Equal(t, "forbidden", apiErrorCode(t, err))
	svc.AssertExpectations(t)
}

// ---- AdminList ----

func TestApplicationController_AdminList_Success(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	apps := []*models.UserApplicationStatus{
		{UserID: 1, CompanyID: 2, Status: "document_screening"},
	}
	svc.On("ListForAdmin", uint(1), uint(2), "document_screening", (*uint)(nil), "", 50, 0).Return(apps, int64(1), nil)

	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/applications?user_id=1&company_id=2&status=document_screening", nil), nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(svc).AdminList, testsupport.NewCtx(req, rec), http.StatusOK)

	var resp map[string]any
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	assert.Equal(t, float64(1), resp["total"])
	svc.AssertExpectations(t)
}

func TestApplicationController_AdminList_NoFilters(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	svc.On("ListForAdmin", uint(0), uint(0), "", (*uint)(nil), "", 50, 0).Return([]*models.UserApplicationStatus{}, int64(0), nil)

	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/applications", nil), nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(svc).AdminList, testsupport.NewCtx(req, rec), http.StatusOK)
	svc.AssertExpectations(t)
}

func TestApplicationController_AdminList_InvalidUserID(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/admin/applications?user_id=abc", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, applicationcontrollers.NewApplicationController(nil).AdminList, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

// TestApplicationController_ListLimit は応募一覧の limit/offset が上限付きでサービスへ渡り、
// total が返した件数ではなく総件数になることを検証する（SOCAIAGENT-739）。
func TestApplicationController_ListLimit(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantLimit  int
		wantOffset int
	}{
		{name: "未指定は50件", query: "", wantLimit: 50, wantOffset: 0},
		{name: "巨大な limit は上限で頭打ち", query: "?limit=1000000", wantLimit: httpapi.MaxListLimit, wantOffset: 0},
		{name: "offset を渡す", query: "?limit=20&offset=40", wantLimit: 20, wantOffset: 40},
		{name: "不正な値は既定値", query: "?limit=-1&offset=abc", wantLimit: 50, wantOffset: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &mocks.ApplicationServiceMock{}
			svc.On("ListForAdmin", uint(0), uint(0), "", (*uint)(nil), "", tt.wantLimit, tt.wantOffset).
				Return([]*models.UserApplicationStatus{{UserID: 1, CompanyID: 2}}, int64(321), nil)
			req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/applications"+tt.query, nil), nil)
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, newApplicationController(svc).AdminList, testsupport.NewCtx(req, rec), http.StatusOK)

			var resp map[string]any
			require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
			assert.Equal(t, float64(321), resp["total"])
			svc.AssertExpectations(t)
		})
	}
}

// TestApplicationController_AdminList_ScopedToSchool は担当校フィルタがクエリまで届くことを検証する(#1157)。
// 先生が他校の生徒の user_id を指定しても、学校で絞り込まれたクエリになるため他校のデータは返らない。
func TestApplicationController_AdminList_ScopedToSchool(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	svc.On("ListForAdmin", uint(42), uint(0), "", uintPtr(5), "", 50, 0).Return([]*models.UserApplicationStatus{}, int64(0), nil)

	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/applications?user_id=42", nil), uintPtr(5))
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(svc).AdminList, testsupport.NewCtx(req, rec), http.StatusOK)
	svc.AssertExpectations(t)
}

// TestApplicationController_AdminList_RequiresSchoolScope は
// EchoAdminSchoolScope 未適用のルートから呼ばれた場合に fail-closed になることを検証する(#1157)。
func TestApplicationController_AdminList_RequiresSchoolScope(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	req := httptest.NewRequest(http.MethodGet, "/api/admin/applications", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(svc).AdminList, testsupport.NewCtx(req, rec), http.StatusForbidden)
	svc.AssertNotCalled(t, "ListForAdmin", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// ---- List ----

func TestApplicationController_List_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/applications", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, applicationcontrollers.NewApplicationController(nil).List, testsupport.NewCtx(req, rec), http.StatusUnauthorized)
}

func TestApplicationController_List_ServiceError(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	svc.On("GetApplicationsByUser", uint(1)).Return(nil, errors.New("DB error"))

	req := httptest.NewRequest(http.MethodGet, "/api/applications", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(svc).List, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	svc.AssertExpectations(t)
}

func TestApplicationController_List_Success(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	apps := []*models.UserApplicationStatus{
		{UserID: 1, CompanyID: 10, Status: "applied"},
		{UserID: 1, CompanyID: 20, Status: "interview"},
	}
	svc.On("GetApplicationsByUser", uint(1)).Return(apps, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/applications?user_id=999", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(svc).List, testsupport.NewCtx(req, rec), http.StatusOK)

	var resp map[string]any
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	assert.Equal(t, float64(2), resp["total"])
	svc.AssertExpectations(t)
}

// ---- GetCorrelation ----

func TestApplicationController_GetCorrelation_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/applications/correlation", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, applicationcontrollers.NewApplicationController(nil).GetCorrelation, testsupport.NewCtx(req, rec), http.StatusUnauthorized)
}

func TestApplicationController_GetCorrelation_Success(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	data := []map[string]any{{"company_id": 1, "pass_rate": 0.75}}
	svc.On("GetCorrelation", uint(1), uint(0)).Return(data, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/applications/correlation", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(svc).GetCorrelation, testsupport.NewCtx(req, rec), http.StatusOK)

	var resp map[string]any
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	assert.Equal(t, float64(1), resp["total"])
	svc.AssertExpectations(t)
}

func TestApplicationController_GetCorrelation_Forbidden(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	svc.On("GetCorrelation", uint(1), uint(99)).Return(nil, shared.ErrForbidden)

	req := httptest.NewRequest(http.MethodGet, "/api/applications/correlation?company_id=99", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(svc).GetCorrelation, testsupport.NewCtx(req, rec), http.StatusForbidden)
	svc.AssertExpectations(t)
}

func TestApplicationController_GetCorrelation_OwnerCompany(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	data := []map[string]any{{"match_score": 0.8, "status": "offered"}}
	svc.On("GetCorrelation", uint(1), uint(10)).Return(data, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/applications/correlation?company_id=10", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(svc).GetCorrelation, testsupport.NewCtx(req, rec), http.StatusOK)
	svc.AssertExpectations(t)
}

// ---- HR applications (#1083) ----

func TestApplicationController_HRList_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/hr/applications?company_id=10", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, applicationcontrollers.NewApplicationController(nil).HRList, testsupport.NewCtx(req, rec), http.StatusUnauthorized)
}

func TestApplicationController_HRList_MissingCompanyID(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/hr/applications", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, applicationcontrollers.NewApplicationController(nil).HRList, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestApplicationController_HRList_Forbidden(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	svc.On("ListForOwner", uint(1), uint(99), "", 50, 0).Return(nil, int64(0), shared.ErrForbidden)
	req := httptest.NewRequest(http.MethodGet, "/api/hr/applications?company_id=99", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(svc).HRList, testsupport.NewCtx(req, rec), http.StatusForbidden)
	svc.AssertExpectations(t)
}

func TestApplicationController_HRUpdateStatus_Forbidden(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	svc.On("UpdateStatusAsOwner", uint(5), uint(1), "document_screening", mock.Anything).Return(nil, shared.ErrForbidden)
	body, _ := json.Marshal(map[string]string{"status": "document_screening"})
	req := httptest.NewRequest(http.MethodPatch, "/api/hr/applications/5/status", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("5")
	testsupport.AssertStatus(t, newApplicationController(svc).HRUpdateStatus, c, http.StatusForbidden)
	svc.AssertExpectations(t)
}

func TestApplicationController_HRUpdateStatus_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodPatch, "/api/hr/applications/5/status", nil)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("5")
	testsupport.AssertStatus(t, applicationcontrollers.NewApplicationController(nil).HRUpdateStatus, c, http.StatusUnauthorized)
}

// SOCAIAGENT-776: コードの無いエラー（DB 障害など）は 500 にし、本文に内部の文言を出さない。
// invalid_status は入力エラーなので 400 のまま。コード付きは今までどおり。
func TestApplicationController_MapError(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{name: "無効なステータスは400", err: errors.New("invalid_status: 無効なステータス x"), wantStatus: http.StatusBadRequest},
		{name: "コードの無いエラーは500", err: errors.New("ステータス更新エラー: dial tcp 10.0.0.1:3306: connection refused"), wantStatus: http.StatusInternalServerError, wantCode: "INTERNAL_ERROR"},
		{name: "応募が無いは404", err: errors.New("application_not_found: 応募データが見つかりません: record not found"), wantStatus: http.StatusNotFound, wantCode: "application_not_found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &mocks.ApplicationServiceMock{}
			svc.On("UpdateStatus", uint(1), uint(1), "interview_in_progress", (*string)(nil), false).Return(nil, tt.err)

			body, _ := json.Marshal(map[string]any{"status": "interview_in_progress"})
			req := httptest.NewRequest(http.MethodPut, "/api/applications/1", bytes.NewBuffer(body))
			req.Header.Set("Content-Type", "application/json")
			req = testsupport.WithUserID(req, 1)
			c := testsupport.NewCtx(req, httptest.NewRecorder())
			c.SetParamNames("id")
			c.SetParamValues("1")

			err := newApplicationController(svc).UpdateStatus(c)
			var he *echo.HTTPError
			require.ErrorAs(t, err, &he)
			assert.Equal(t, tt.wantStatus, he.Code)
			if tt.wantCode != "" {
				assert.Equal(t, tt.wantCode, apiErrorCode(t, err))
			} else {
				// invalid_status の本文は今までどおり文字列
				assert.Equal(t, tt.err.Error(), he.Message)
			}
			assert.NotContains(t, fmt.Sprint(he.Message), "dial tcp")
		})
	}
}

type fakeStudentInterviews struct {
	askedUserID uint
	got         map[uint][]models.SelectionInterview
	err         error
}

func (f *fakeStudentInterviews) InterviewsForStudent(_ context.Context, userID uint, _ []*models.UserApplicationStatus) (map[uint][]models.SelectionInterview, error) {
	f.askedUserID = userID
	return f.got, f.err
}

// 本選考の面接の予定は JWT の本人分だけを添える（SOCAIAGENT-911）。
func TestApplicationController_List_面接の予定を添える(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	apps := []*models.UserApplicationStatus{{ID: 3, UserID: 1, CompanyID: 10, Status: "interview_scheduled"}, {ID: 4, UserID: 1, CompanyID: 20, Status: "applied"}}
	svc.On("GetApplicationsByUser", uint(1)).Return(apps, nil)
	ivs := &fakeStudentInterviews{got: map[uint][]models.SelectionInterview{3: {{ID: 9, ApplicationID: 3, MeetingURL: "https://zoom.us/j/1"}}}}
	ctrl := newApplicationController(svc)
	ctrl.SetSelectionInterviews(ivs)

	req := httptest.NewRequest(http.MethodGet, "/api/applications?user_id=999", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, ctrl.List, testsupport.NewCtx(req, rec), http.StatusOK)

	var resp struct {
		Applications []struct {
			ID         uint `json:"id"`
			Interviews []struct {
				MeetingURL string `json:"meeting_url"`
			} `json:"interviews"`
		} `json:"applications"`
	}
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	assert.Equal(t, uint(1), ivs.askedUserID)
	require.Len(t, resp.Applications, 2)
	assert.Len(t, resp.Applications[0].Interviews, 1)
	assert.NotNil(t, resp.Applications[1].Interviews)
	assert.Empty(t, resp.Applications[1].Interviews)

	ivs.err = errors.New("db")
	rec = httptest.NewRecorder()
	testsupport.AssertStatus(t, ctrl.List, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
}

// 公開日時前の不採用は、学生の一覧に不合格前の状態で返す（SOCAIAGENT-911）。
func TestApplicationController_List_公開日時前の不採用を見せない(t *testing.T) {
	later := time.Now().Add(time.Hour)
	earlier := time.Now().Add(-time.Hour)
	prevUpdated := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	rejectedAt := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	before := "interview_scheduled"
	svc := &mocks.ApplicationServiceMock{}
	apps := []*models.UserApplicationStatus{
		{ID: 3, UserID: 1, Status: "rejected", StatusUpdatedAt: &rejectedAt, ResultDiscloseAt: &later, StatusBeforeResult: &before, StatusUpdatedAtBeforeResult: &prevUpdated},
		{ID: 4, UserID: 1, Status: "rejected", StatusUpdatedAt: &rejectedAt, ResultDiscloseAt: &earlier},
	}
	svc.On("GetApplicationsByUser", uint(1)).Return(apps, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/applications", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(svc).List, testsupport.NewCtx(req, rec), http.StatusOK)

	body := rec.Body.String()
	var resp struct {
		Applications []struct {
			Status          string     `json:"status"`
			StatusUpdatedAt *time.Time `json:"status_updated_at"`
		} `json:"applications"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &resp))
	require.Len(t, resp.Applications, 2)
	assert.Equal(t, "interview_scheduled", resp.Applications[0].Status)
	assert.True(t, resp.Applications[0].StatusUpdatedAt.Equal(prevUpdated))
	assert.Equal(t, "rejected", resp.Applications[1].Status)
	assert.NotContains(t, body, "result_disclose_at")
	assert.NotContains(t, body, "status_before_result")
}

// 管理者の一覧は氏名の検索語をサービスへ渡し、学生の氏名を返す（SOCAIAGENT-1014）。
func TestApplicationController_AdminList_StudentName(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	apps := []*models.UserApplicationStatus{
		{ID: 9, UserID: 1, CompanyID: 2, Status: "applied", User: models.User{ID: 1, Name: "テスト太郎", Email: "taro@example.test"}},
	}
	svc.On("ListForAdmin", uint(0), uint(0), "", (*uint)(nil), "テスト", 50, 0).Return(apps, int64(1), nil)

	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/applications?q=%E3%83%86%E3%82%B9%E3%83%88", nil), nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(svc).AdminList, testsupport.NewCtx(req, rec), http.StatusOK)

	var resp struct {
		Applications []map[string]any `json:"applications"`
	}
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	require.Len(t, resp.Applications, 1)
	assert.Equal(t, "テスト太郎", resp.Applications[0]["user_name"])
	assert.Equal(t, "taro@example.test", resp.Applications[0]["user_email"])
	svc.AssertExpectations(t)
}

// 長すぎる q は 400（切り捨てない）。
func TestApplicationController_AdminList_LongQueryIs400(t *testing.T) {
	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/applications?q="+strings.Repeat("a", 101), nil), nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(&mocks.ApplicationServiceMock{}).AdminList, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

// 企業オーナー向けの一覧には学生の氏名を出さない。
func TestApplicationController_HRList_OmitsStudentName(t *testing.T) {
	svc := &mocks.ApplicationServiceMock{}
	apps := []*models.UserApplicationStatus{
		{ID: 9, UserID: 1, CompanyID: 2, Status: "applied", User: models.User{ID: 1, Name: "テスト太郎"}},
	}
	svc.On("ListForOwner", uint(5), uint(2), "", 50, 0).Return(apps, int64(1), nil)

	req := httptest.NewRequest(http.MethodGet, "/api/hr/applications?company_id=2", nil)
	req = testsupport.WithUserID(req, 5)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newApplicationController(svc).HRList, testsupport.NewCtx(req, rec), http.StatusOK)

	assert.NotContains(t, rec.Body.String(), "user_name")
	assert.NotContains(t, rec.Body.String(), "user_email")
	assert.NotContains(t, rec.Body.String(), "テスト太郎")
	svc.AssertExpectations(t)
}

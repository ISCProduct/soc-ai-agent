package admin_test

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/services/auth"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// 本文に出てはいけない DB の文言
var errAdminDBDown = errors.New("dial tcp 10.0.0.1:3306: connection refused")

func adminCtx(method, path, body string) (echo.Context, *httptest.ResponseRecorder) {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	return ctx, rec
}

// TestAdminCompanyController_NotFoundVsInternal は、企業の取得の失敗を
// 「存在しない」は 404、DB 障害は 500（本文に DB の文言を出さない）に分けることを見る（SOCAIAGENT-776）。
// 以前は DB 障害も 404 company not found にしていて、ログも残らなかった。
func TestAdminCompanyController_NotFoundVsInternal(t *testing.T) {
	targets := []struct {
		name    string
		method  string
		body    string
		handler func(*admincontrollers.AdminCompanyController) func(echo.Context) error
	}{
		{name: "Get", method: http.MethodGet, handler: func(c *admincontrollers.AdminCompanyController) func(echo.Context) error { return c.Get }},
		{name: "Update", method: http.MethodPut, body: `{}`, handler: func(c *admincontrollers.AdminCompanyController) func(echo.Context) error { return c.Update }},
		{name: "Publish", method: http.MethodPatch, handler: func(c *admincontrollers.AdminCompanyController) func(echo.Context) error { return c.Publish }},
		{name: "Verify", method: http.MethodPatch, body: `{"verified":true}`, handler: func(c *admincontrollers.AdminCompanyController) func(echo.Context) error { return c.Verify }},
		{name: "Reject", method: http.MethodPatch, handler: func(c *admincontrollers.AdminCompanyController) func(echo.Context) error { return c.Reject }},
	}
	cases := []struct {
		name       string
		err        error
		wantStatus int
	}{
		{name: "存在しないは404", err: gorm.ErrRecordNotFound, wantStatus: http.StatusNotFound},
		{name: "DB障害は500", err: errAdminDBDown, wantStatus: http.StatusInternalServerError},
	}
	for _, tg := range targets {
		for _, tc := range cases {
			t.Run(tg.name+"/"+tc.name, func(t *testing.T) {
				repo := &mocks.CompanyRepositoryMock{}
				repo.On("FindByID", uint(1)).Return(nil, tc.err)
				ctx, rec := adminCtx(tg.method, "/api/admin/companies/1", tg.body)
				testsupport.AssertStatus(t, tg.handler(newAdminCompanyController(repo, nil)), ctx, tc.wantStatus)
				if strings.Contains(rec.Body.String(), "dial tcp") {
					t.Errorf("本文に DB の文言が出ている: %s", rec.Body.String())
				}
			})
		}
	}
}

// TestAdminUserController_NotFoundVsInternal は、ユーザーの取得の失敗を分けることを見る（SOCAIAGENT-776）。
// GetUserByID は、見つからないとき (nil, nil)、DB 障害のとき (nil, err) を返す。
func TestAdminUserController_NotFoundVsInternal(t *testing.T) {
	targets := []struct {
		name    string
		method  string
		body    string
		handler func(*admincontrollers.AdminUserController) func(echo.Context) error
	}{
		{name: "Update", method: http.MethodPut, body: `{"is_admin":true}`, handler: func(c *admincontrollers.AdminUserController) func(echo.Context) error { return c.Update }},
		{name: "Delete", method: http.MethodDelete, handler: func(c *admincontrollers.AdminUserController) func(echo.Context) error { return c.Delete }},
	}
	cases := []struct {
		name       string
		err        error
		wantStatus int
	}{
		{name: "存在しないは404", err: nil, wantStatus: http.StatusNotFound},
		{name: "DB障害は500", err: errAdminDBDown, wantStatus: http.StatusInternalServerError},
	}
	for _, tg := range targets {
		for _, tc := range cases {
			t.Run(tg.name+"/"+tc.name, func(t *testing.T) {
				repo := &mocks.UserRepositoryMock{}
				repo.On("GetUserByID", uint(1)).Return(nil, tc.err)
				c := admincontrollers.NewAdminUserController(repo, nil)
				// Delete は削除のサービスが無いと 503 になる。取得の失敗で先に返るので、中身は空でよい
				c.SetDeletionService(&auth.UserDeletionService{})
				ctx, rec := adminCtx(tg.method, "/api/admin/users/1", tg.body)
				testsupport.AssertStatus(t, tg.handler(c), ctx, tc.wantStatus)
				if strings.Contains(rec.Body.String(), "dial tcp") {
					t.Errorf("本文に DB の文言が出ている: %s", rec.Body.String())
				}
			})
		}
	}
}

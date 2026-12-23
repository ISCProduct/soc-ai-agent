package auth_test

// SOCAIAGENT-1078: Service の番兵エラーを文脈付きで包んで返しても、応答のステータスが変わらないこと。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/services/auth"

	"github.com/labstack/echo/v4"
)

func TestAuthController_番兵エラーは包んでも同じステータス(t *testing.T) {
	regReq := auth.RegisterRequest{Email: "dup@example.com", Password: "pass1234", Name: "テスト"}
	jsonReq := func(method, path string, body any, userID uint) *http.Request {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewBuffer(b))
		r.Header.Set("Content-Type", "application/json")
		if userID != 0 {
			r = testsupport.WithUserID(r, userID)
		}
		return r
	}
	routes := []struct {
		name     string
		sentinel error
		want     int
		run      func(svc *mocks.AuthServiceMock, err error) (func(echo.Context) error, *http.Request)
	}{
		{"登録: 登録済み", auth.ErrEmailAlreadyExists, http.StatusConflict, func(svc *mocks.AuthServiceMock, err error) (func(echo.Context) error, *http.Request) {
			svc.On("Register", regReq, uint(0), uint(0)).Return(nil, err)
			return newAuthController(svc).Register, jsonReq(http.MethodPost, "/api/auth/register", regReq, 0)
		}},
		{"仮登録: 登録済み", auth.ErrEmailAlreadyExists, http.StatusConflict, func(svc *mocks.AuthServiceMock, err error) (func(echo.Context) error, *http.Request) {
			svc.On("RequestRegistration", "dup@example.com").Return(err)
			return newAuthController(svc).RequestRegistration, jsonReq(http.MethodPost, "/api/auth/request-registration", map[string]string{"email": "dup@example.com"}, 0)
		}},
		{"ユーザー取得: ユーザー無し", auth.ErrUserNotFound, http.StatusNotFound, func(svc *mocks.AuthServiceMock, err error) (func(echo.Context) error, *http.Request) {
			svc.On("GetUser", uint(1)).Return(nil, err)
			return newAuthController(svc).GetUser, testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/auth/user", nil), 1)
		}},
		{"プロフィール更新: ユーザー無し", auth.ErrUserNotFound, http.StatusNotFound, func(svc *mocks.AuthServiceMock, err error) (func(echo.Context) error, *http.Request) {
			svc.On("UpdateProfile", auth.UpdateProfileRequest{UserID: 1, Name: "更新太郎"}).Return(nil, err)
			return newAuthController(svc).UpdateProfile, jsonReq(http.MethodPut, "/api/auth/profile", map[string]any{"name": "更新太郎"}, 1)
		}},
	}
	for _, rt := range routes {
		for _, wrap := range []struct {
			name string
			err  error
		}{
			{"そのまま", rt.sentinel},
			{"包んだ", fmt.Errorf("ctx: %w", rt.sentinel)},
		} {
			t.Run(rt.name+"/"+wrap.name, func(t *testing.T) {
				svc := &mocks.AuthServiceMock{}
				handler, req := rt.run(svc, wrap.err)
				testsupport.AssertStatus(t, handler, testsupport.NewCtx(req, httptest.NewRecorder()), rt.want)
				svc.AssertExpectations(t)
			})
		}
	}
}

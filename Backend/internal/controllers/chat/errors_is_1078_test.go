package chat_test

// SOCAIAGENT-1078: Service の番兵エラーを文脈付きで包んで返しても、応答のステータスが変わらないこと。

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/services/shared"

	"github.com/labstack/echo/v4"
)

func TestChatController_番兵エラーは包んでも同じステータス(t *testing.T) {
	toggle := func(chatSvc *mocks.ChatServiceMock, matchSvc *mocks.MatchingServiceMock, err error) (func(echo.Context) error, *http.Request) {
		matchSvc.On("ToggleFavorite", uint(5), uint(1)).Return(err)
		req := httptest.NewRequest(http.MethodPost, "/api/chat/favorite", bytes.NewBufferString(`{"match_id":5}`))
		req.Header.Set("Content-Type", "application/json")
		return newChatController(chatSvc, matchSvc, nil, nil, nil).ToggleFavorite, testsupport.WithUserID(req, 1)
	}
	routes := []struct {
		name     string
		sentinel error
		want     int
		run      func(chatSvc *mocks.ChatServiceMock, matchSvc *mocks.MatchingServiceMock, err error) (func(echo.Context) error, *http.Request)
	}{
		{"チャット: 他人のセッション", shared.ErrForbidden, http.StatusForbidden, func(chatSvc *mocks.ChatServiceMock, _ *mocks.MatchingServiceMock, err error) (func(echo.Context) error, *http.Request) {
			chatSvc.On("ClaimSessionOwnership", "s1", uint(1)).Return(nil)
			chatSvc.On("SessionHasOtherUserMessages", "s1", uint(1)).Return(false, err)
			req := httptest.NewRequest(http.MethodPost, "/api/chat", bytes.NewBufferString(`{"session_id":"s1","message":"hello"}`))
			req.Header.Set("Content-Type", "application/json")
			return newChatController(chatSvc, nil, nil, nil, nil).Chat, testsupport.WithUserID(req, 1)
		}},
		{"履歴: 他人のセッション", shared.ErrForbidden, http.StatusForbidden, func(chatSvc *mocks.ChatServiceMock, _ *mocks.MatchingServiceMock, err error) (func(echo.Context) error, *http.Request) {
			chatSvc.On("SessionHasOtherUserMessages", "s1", uint(1)).Return(false, err)
			return newChatController(chatSvc, nil, nil, nil, nil).GetHistory, testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/chat/history?session_id=s1", nil), 1)
		}},
		{"お気に入り: 他人の推薦", shared.ErrForbidden, http.StatusForbidden, toggle},
		{"お気に入り: 推薦無し", shared.ErrNotFound, http.StatusNotFound, toggle},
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
				chatSvc, matchSvc := &mocks.ChatServiceMock{}, &mocks.MatchingServiceMock{}
				handler, req := rt.run(chatSvc, matchSvc, wrap.err)
				testsupport.AssertStatus(t, handler, testsupport.NewCtx(req, httptest.NewRecorder()), rt.want)
				chatSvc.AssertExpectations(t)
				matchSvc.AssertExpectations(t)
			})
		}
	}
}

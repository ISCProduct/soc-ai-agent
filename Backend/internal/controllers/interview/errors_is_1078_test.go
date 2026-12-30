package interview_test

// SOCAIAGENT-1078: Service の番兵エラーを文脈付きで包んで返しても、応答のステータスが変わらないこと。

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	interviewcontrollers "Backend/internal/controllers/interview"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/services/interview"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/mock"
)

func TestInterviewController_番兵エラーは包んでも同じステータス(t *testing.T) {
	sendReport := func(svc *mocks.InterviewServiceMock, err error) (func(echo.Context) error, echo.Context) {
		svc.On("SendReportEmail", uint(1), uint(2)).Return(err)
		req := testsupport.WithUserID(httptest.NewRequest(http.MethodPost, "/api/interviews/2/send-report", nil), 1)
		c := testsupport.NewCtx(req, httptest.NewRecorder())
		c.SetParamNames("id")
		c.SetParamValues("2")
		return newInterviewController(svc).SendReport, c
	}
	realtimeJSON := func(path, body string) echo.Context {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		return testsupport.NewCtx(testsupport.WithUserID(req, 1), httptest.NewRecorder())
	}
	routes := []struct {
		name     string
		sentinel error
		want     int
		run      func(svc *mocks.InterviewServiceMock, err error) (func(echo.Context) error, echo.Context)
	}{
		{"レポート送信: ユーザー無し", interview.ErrUserNotFound, http.StatusNotFound, sendReport},
		{"レポート送信: レポート無し", interview.ErrReportNotFound, http.StatusNotFound, sendReport},
		{"レポート送信: ゲスト", interview.ErrGuestNoEmailReport, http.StatusForbidden, sendReport},
		{"realtime トークン: 容量超過", interview.ErrRealtimeCapacityExceeded, http.StatusTooManyRequests, func(svc *mocks.InterviewServiceMock, err error) (func(echo.Context) error, echo.Context) {
			svc.On("CreateRealtimeToken", mock.Anything, uint(1), uint(2)).Return("", err)
			return interviewcontrollers.NewRealtimeController(svc, nil).Token, realtimeJSON("/api/realtime/token", `{"interview_id":2}`)
		}},
		{"realtime 通話: 容量超過", interview.ErrRealtimeCapacityExceeded, http.StatusTooManyRequests, func(svc *mocks.InterviewServiceMock, err error) (func(echo.Context) error, echo.Context) {
			svc.On("CreateRealtimeCall", mock.Anything, uint(1), uint(2), mock.Anything).Return("", err)
			return interviewcontrollers.NewRealtimeController(svc, nil).Call, realtimeJSON("/api/realtime/call", `{"interview_id":2,"sdp":"v=0"}`)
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
				svc := &mocks.InterviewServiceMock{}
				handler, c := rt.run(svc, wrap.err)
				testsupport.AssertStatus(t, handler, c, rt.want)
				svc.AssertExpectations(t)
			})
		}
	}
}

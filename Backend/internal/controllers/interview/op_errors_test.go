package interview_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/services/interview"
	"Backend/internal/services/shared"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// errDBDown は DB 障害のときのエラー。本文に出てはいけない内部の文言を含む
var errDBDown = errors.New("dial tcp 10.0.0.1:3306: connection refused")

// assertNoLeak は、応答の本文に内部のエラー文が含まれないことを確かめる
func assertNoLeak(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if strings.Contains(rec.Body.String(), "dial tcp") {
		t.Errorf("本文に DB の文言が出ている: %s", rec.Body.String())
	}
}

type opCase struct {
	name       string
	err        error
	wantStatus int
}

// 取得・開始・終了・発話の保存に共通するエラーの写し方（SOCAIAGENT-776）
var commonOpCases = []opCase{
	{name: "存在しないは404", err: fmt.Errorf("find: %w", gorm.ErrRecordNotFound), wantStatus: http.StatusNotFound},
	{name: "DB障害は500", err: errDBDown, wantStatus: http.StatusInternalServerError},
	{name: "他人のセッションは403", err: shared.ErrForbidden, wantStatus: http.StatusForbidden},
}

func opCtx(method, path, body string) (echo.Context, *httptest.ResponseRecorder) {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
	}
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("5")
	return c, rec
}

func TestInterviewController_OpErrors(t *testing.T) {
	type target struct {
		name    string
		extra   []opCase // この操作だけの 400
		setup   func(svc *mocks.InterviewServiceMock, err error)
		handler func(svc *mocks.InterviewServiceMock) func(echo.Context) error
		method  string
		path    string
		body    string
	}
	utterBody, _ := json.Marshal(map[string]string{"role": "user", "text": "hello"})
	targets := []target{
		{
			name: "Get",
			setup: func(svc *mocks.InterviewServiceMock, err error) {
				svc.On("GetSessionDetail", uint(1), uint(5)).Return(nil, err)
			},
			handler: func(svc *mocks.InterviewServiceMock) func(echo.Context) error { return newInterviewController(svc).Get },
			method:  http.MethodGet, path: "/api/interviews/5",
		},
		{
			name:  "Start",
			extra: []opCase{{name: "終了済みは400", err: shared.ErrSessionFinished, wantStatus: http.StatusBadRequest}},
			setup: func(svc *mocks.InterviewServiceMock, err error) {
				svc.On("StartSession", uint(1), uint(5)).Return(nil, err)
			},
			handler: func(svc *mocks.InterviewServiceMock) func(echo.Context) error {
				return newInterviewController(svc).Start
			},
			method: http.MethodPost, path: "/api/interviews/5/start",
		},
		{
			name: "Finish",
			setup: func(svc *mocks.InterviewServiceMock, err error) {
				svc.On("FinishSession", uint(1), uint(5)).Return(nil, err)
			},
			handler: func(svc *mocks.InterviewServiceMock) func(echo.Context) error {
				return newInterviewController(svc).Finish
			},
			method: http.MethodPost, path: "/api/interviews/5/finish",
		},
		{
			name: "AddUtterance",
			extra: []opCase{
				{name: "発話が長すぎるは400", err: interview.ErrUtteranceTooLong, wantStatus: http.StatusBadRequest},
				{name: "発話が多すぎるは400", err: interview.ErrTooManyUtterances, wantStatus: http.StatusBadRequest},
				{name: "話者が不正は400", err: interview.ErrInvalidUtteranceRole, wantStatus: http.StatusBadRequest},
				{name: "本文が空は400", err: interview.ErrEmptyUtteranceText, wantStatus: http.StatusBadRequest},
				{name: "冪等キーが長すぎるは400", err: interview.ErrClientUtteranceIDTooLong, wantStatus: http.StatusBadRequest},
			},
			setup: func(svc *mocks.InterviewServiceMock, err error) {
				svc.On("SaveUtterance", uint(1), uint(5), "user", "hello", "").Return(err)
			},
			handler: func(svc *mocks.InterviewServiceMock) func(echo.Context) error {
				return newInterviewController(svc).AddUtterance
			},
			method: http.MethodPost, path: "/api/interviews/5/utterances", body: string(utterBody),
		},
	}
	for _, tg := range targets {
		for _, tc := range append(append([]opCase{}, commonOpCases...), tg.extra...) {
			t.Run(tg.name+"/"+tc.name, func(t *testing.T) {
				svc := &mocks.InterviewServiceMock{}
				tg.setup(svc, tc.err)
				c, rec := opCtx(tg.method, tg.path, tg.body)
				testsupport.AssertStatus(t, tg.handler(svc), c, tc.wantStatus)
				assertNoLeak(t, rec)
				// 400 の本文は今までどおりエラーの文言
				if tc.wantStatus == http.StatusBadRequest && !strings.Contains(rec.Body.String(), tc.err.Error()) {
					t.Errorf("400 の本文に %q が無い: %s", tc.err.Error(), rec.Body.String())
				}
			})
		}
	}
}

func TestInterviewController_List_InternalError(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/interviews", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	svc := &mocks.InterviewServiceMock{}
	svc.On("ListSessions", uint(1), 20, 0).Return([]interview.InterviewSessionResponse(nil), int64(0), errDBDown)
	testsupport.AssertStatus(t, newInterviewController(svc).List, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	assertNoLeak(t, rec)
}

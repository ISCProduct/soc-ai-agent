package es

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"

	"github.com/labstack/echo/v4"
)

// 止まっている RAG の URL を作る（サーバーを立ててすぐ閉じる）。
func stoppedRAGURL(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close()
	return url
}

// RAG に接続できないとき、添削・書き換えとも 502 と固定文言を返し、
// 接続先や接続エラーの中身は応答に出さずログにだけ残す（SOCAIAGENT-970）。
func TestESReviewAndRewrite_RAG停止時は502と固定文言(t *testing.T) {
	cases := []struct {
		name string
		path string
		body string
		call func(echo.Context) error
	}{
		{"添削", "/api/es/review", `{"es_text": "元の文章"}`,
			func(c echo.Context) error { return NewESReviewController(nil).Review(c) }},
		{"書き換え", "/api/es/rewrite", `{"original_text": "元の文章"}`,
			func(c echo.Context) error { return NewESRewriteController(nil).Rewrite(c) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			url := stoppedRAGURL(t)
			t.Setenv("RAG_REVIEW_URL", url)

			var logs bytes.Buffer
			prev := log.Writer()
			log.SetOutput(&logs)
			t.Cleanup(func() { log.SetOutput(prev) })

			ctx, rec := newCtx(http.MethodPost, tc.path, tc.body)
			err := tc.call(ctx)

			var he *echo.HTTPError
			if !errors.As(err, &he) {
				t.Fatalf("err = %v (%T), want *echo.HTTPError", err, err)
			}
			if he.Code != http.StatusBadGateway {
				t.Fatalf("status = %d, want 502", he.Code)
			}
			msg, ok := he.Message.(middleware.APIError)
			if !ok {
				t.Fatalf("message type = %T, want middleware.APIError（共通のエラー形式）", he.Message)
			}
			if msg.Code != httpapi.ErrCodeBadGateway {
				t.Errorf("code = %q, want %q", msg.Code, httpapi.ErrCodeBadGateway)
			}
			if msg.Msg != errESReviewRAGUnavailable {
				t.Errorf("message = %q, want %q", msg.Msg, errESReviewRAGUnavailable)
			}
			host := strings.TrimPrefix(url, "http://")
			if strings.Contains(msg.Msg, host) || strings.Contains(msg.Msg, "RAG") {
				t.Errorf("応答に内部の情報が出ている: %q", msg.Msg)
			}
			if !strings.Contains(logs.String(), "rag request failed") || !strings.Contains(logs.String(), host) {
				t.Errorf("原因がログに残っていない: %q", logs.String())
			}
			// Sentry へ送る Error() には原因が入る（Internal）。応答の JSON には出ない。
			if he.Internal == nil || !strings.Contains(err.Error(), host) {
				t.Errorf("Sentry へ送る内容に原因が入っていない: internal=%v error=%q", he.Internal, err.Error())
			}
			middleware.CustomHTTPErrorHandler(err, ctx)
			if rec.Code != http.StatusBadGateway {
				t.Errorf("応答の status = %d, want 502", rec.Code)
			}
			if body := rec.Body.String(); strings.Contains(body, host) || !strings.Contains(body, httpapi.ErrCodeBadGateway) {
				t.Errorf("応答の JSON が想定と違う（原因が出ている・共通形式でない）: %s", body)
			}
		})
	}
}

// RAG が時間切れのときも 504 と固定文言を返し、原因は Sentry へ送る Error() にだけ入る。
func TestESReviewRequestError_時間切れは504で原因を残す(t *testing.T) {
	cause := fmt.Errorf("Post \"http://rag.internal:8000/review\": %w", context.DeadlineExceeded)
	err := esReviewRequestError(cause)

	var he *echo.HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("err = %v (%T), want *echo.HTTPError", err, err)
	}
	if he.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want 504", he.Code)
	}
	if msg, ok := he.Message.(middleware.APIError); !ok || strings.Contains(msg.Msg, "rag.internal") {
		t.Errorf("応答の形・文言が想定と違う: %#v", he.Message)
	}
	if !errors.Is(he.Internal, context.DeadlineExceeded) || !strings.Contains(err.Error(), "rag.internal") {
		t.Errorf("Sentry へ送る内容に原因が入っていない: internal=%v", he.Internal)
	}
}

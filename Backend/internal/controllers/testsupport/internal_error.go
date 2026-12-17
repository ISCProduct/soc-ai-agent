package testsupport

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

// AssertInternalError は、handler を呼んで、DB 障害が 500 になり、本文に DB の文言を出していないことを確かめる。
func AssertInternalError(t *testing.T, handler func(echo.Context) error, c echo.Context) {
	t.Helper()
	if err := handler(c); err != nil {
		Echo.HTTPErrorHandler(err, c)
	}
	rec := c.Response().Writer.(*httptest.ResponseRecorder)
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("DB 障害の status = %d, want 500 (body=%s)", rec.Code, rec.Body.String())
	}
	for _, leak := range []string{"database is closed", "sql:"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Errorf("本文に DB の文言が出ている: %s", rec.Body.String())
		}
	}
}

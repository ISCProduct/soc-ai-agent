package testsupport

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/labstack/echo/v4"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// ClosedDB は接続を閉じた DB を返す。本物のリポジトリに渡すと、どのクエリも
// database/sql の「sql: database is closed」で失敗する（DB 障害の再現。SOCAIAGENT-967）。
// サービスやリポジトリをモックせず、Controller → Service → Repository を本番と同じ経路で通すために使う。
func ClosedDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectClose()
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	return db
}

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

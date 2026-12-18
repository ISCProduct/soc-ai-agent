package costs

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"Backend/internal/repositories"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPostCompanySearchDiscordAlert(t *testing.T) {
	var got atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got.Store(string(body))
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	if err := postCompanySearchDiscordAlert(srv.URL, "hello discord"); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	raw, _ := got.Load().(string)
	var payload map[string]string
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatalf("invalid json: %v raw=%s", err, raw)
	}
	if payload["content"] != "hello discord" {
		t.Fatalf("content=%q", payload["content"])
	}
}

func TestCompanySearchBudgetService_NotifyDiscord(t *testing.T) {
	var hit atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit.Store(true)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	t.Setenv("COMPANY_SEARCH_ALERT_DISCORD_WEBHOOK_URL", srv.URL)
	t.Setenv("COMPANY_SEARCH_ALERT_SLACK_WEBHOOK_URL", "")
	t.Setenv("REALTIME_ALERT_SLACK_WEBHOOK_URL", "")
	_ = os.Unsetenv("COMPANY_SEARCH_ALERT_EMAILS")
	_ = os.Unsetenv("REALTIME_ALERT_EMAILS")

	s := &CompanySearchBudgetService{
		limit:          10,
		alertThreshold: 5,
		enforce:        true,
	}
	s.notifyIfNeeded(CompanySearchBudgetStatus{
		Month: "2099-01",
		Count: 6,
		Limit: 10,
	})
	if !hit.Load() {
		t.Fatal("expected discord webhook to be called")
	}
}

func TestCompanySearchBudgetService_StatusUsesJSTMonthBoundary(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("gorm.Open: %v", err)
	}

	wantSince := time.Date(2026, 3, 1, 0, 0, 0, 0, jst)
	// 回数は web_search_calls の合計（以前の検索モデルの行は 1 回）で数える（SOCAIAGENT-992）
	// 企業の検索・取得の機能の行だけを数える（職務経歴書レビューの RAG などは除く）
	mock.ExpectQuery("SELECT COALESCE\\(SUM\\(GREATEST\\(web_search_calls, 1\\)\\), 0\\) FROM `api_call_logs` WHERE called_at >= \\? AND feature IN \\(\\?,\\?,\\?,\\?,\\?\\) AND \\(web_search_calls > 0 OR LOWER\\(model\\) LIKE \\?\\)").
		WithArgs(wantSince, "company_search", "company_parse", "company_crawl", "company_job_fetch", "company_research_ondemand_fill", "%search%").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))

	svc := NewCompanySearchBudgetService(repositories.NewAPICallLogRepository(db), nil)
	svc.now = func() time.Time {
		return time.Date(2026, 2, 28, 15, 30, 0, 0, time.UTC) // JST では 2026-03-01 00:30
	}

	status, err := svc.Status()
	if err != nil {
		t.Fatalf("Status err: %v", err)
	}
	if status.Month != "2026-03" {
		t.Fatalf("Month = %q, want 2026-03", status.Month)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

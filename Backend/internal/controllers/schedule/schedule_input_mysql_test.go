package schedule_test

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/labstack/echo/v4"
	gormMySQL "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	schedulecontrollers "Backend/internal/controllers/schedule"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/repositories"
	schedulesvc "Backend/internal/services/schedule"
)

// SOCAIAGENT-972: 予定の作成・更新は、一覧に無い選考段階と、列の長さを超える文字列を 400 で断り、保存しない。
// 以前は段階を検査せず、長すぎる文字列は DB エラー（500）になっていた。
// 実際の MySQL（本番と同じ列の長さ）のリポジトリで、HTTP ハンドラから作成・更新を叩いて確かめる。

// scheduleEventsDDL は migrations/000001_init_schema.up.sql の schedule_events と同じ定義。
const scheduleEventsDDL = "CREATE TABLE `schedule_events` (" +
	"`id` bigint unsigned NOT NULL AUTO_INCREMENT," +
	"`user_id` bigint unsigned NOT NULL," +
	"`company_name` varchar(255) NOT NULL," +
	"`stage` varchar(50) NOT NULL," +
	"`title` varchar(255) DEFAULT NULL," +
	"`scheduled_at` datetime(3) NOT NULL," +
	"`notes` text," +
	"`google_calendar_event_id` varchar(255) DEFAULT NULL," +
	"`created_at` datetime(3) DEFAULT NULL," +
	"`updated_at` datetime(3) DEFAULT NULL," +
	"PRIMARY KEY (`id`)" +
	") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci"

func openScheduleMySQL(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	cfg, err := mysqlDriver.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.DBName = ""
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	suffix := make([]byte, 6)
	_, _ = rand.Read(suffix)
	name := fmt.Sprintf("schedule_input_972_%x", suffix)
	if _, err := admin.Exec("CREATE DATABASE `" + name + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec("DROP DATABASE `" + name + "`")
		_ = admin.Close()
	})
	cfg.DBName = name
	cfg.ParseTime = true
	db, err := gorm.Open(gormMySQL.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.Exec(scheduleEventsDDL).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func newScheduleMySQLEcho(db *gorm.DB) *echo.Echo {
	ctrl := schedulecontrollers.NewScheduleController(schedulesvc.NewScheduleService(repositories.NewScheduleRepository(db)))
	e := echo.New()
	e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
	e.POST("/api/schedule", ctrl.Create)
	e.PUT("/api/schedule/:id", ctrl.Update)
	return e
}

func sendSchedule(t *testing.T, e *echo.Echo, method, target string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, _ := json.Marshal(body)
	req := testsupport.WithUserID(httptest.NewRequest(method, target, bytes.NewReader(raw)), 1)
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

// scheduleInputCases は境界値。全角は1文字として数える（MySQL の varchar と同じ）。
var scheduleInputCases = []struct {
	name      string
	field     string
	value     string
	wantValid bool
}{
	{"会社名 255 文字（全角）は保存できる", "company_name", strings.Repeat("株", 255), true},
	{"会社名 256 文字（全角）は 400", "company_name", strings.Repeat("株", 256), false},
	{"会社名 256 文字（半角）は 400", "company_name", strings.Repeat("a", 256), false},
	{"会社名は前後の空白を除いて数える（255 文字＋空白）", "company_name", "  " + strings.Repeat("株", 255) + "  ", true},
	{"タイトル 255 文字（全角）は保存できる", "title", strings.Repeat("面", 255), true},
	{"タイトル 256 文字（全角）は 400", "title", strings.Repeat("面", 256), false},
	{"一覧にある段階は保存できる", "stage", "最終面接", true},
	{"一覧に無い段階は 400", "stage", "es", false},
	{"段階 51 文字は 400", "stage", strings.Repeat("段", 51), false},
	// メモは TEXT 列なのでバイト数で数える（全角は 3 バイト）
	{"メモ 65535 バイトは保存できる", "notes", strings.Repeat("a", 65535), true},
	{"メモ 65536 バイト（全角 21845 文字＋半角 1 文字）は 400", "notes", strings.Repeat("メ", 21845) + "a", false},
}

func TestScheduleCreate_ValidatesInputMySQL(t *testing.T) {
	db := openScheduleMySQL(t)
	e := newScheduleMySQLEcho(db)
	for _, tc := range scheduleInputCases {
		t.Run(tc.name, func(t *testing.T) {
			db.Exec("DELETE FROM schedule_events")
			body := map[string]any{
				"company_name": "テスト株式会社", "stage": "書類選考", "title": "面接",
				"scheduled_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
			}
			body[tc.field] = tc.value
			rec := sendSchedule(t, e, http.MethodPost, "/api/schedule", body)

			var count int64
			db.Model(&models.ScheduleEvent{}).Count(&count)
			if tc.wantValid {
				if rec.Code != http.StatusCreated || count != 1 {
					t.Fatalf("status = %d, 行数 = %d; want 201, 1（本文: %s）", rec.Code, count, rec.Body.String())
				}
				var saved models.ScheduleEvent
				db.First(&saved)
				if tc.field == "company_name" && saved.CompanyName != strings.TrimSpace(tc.value) {
					t.Errorf("会社名の前後の空白が除かれていない: %q", saved.CompanyName)
				}
				return
			}
			if rec.Code != http.StatusBadRequest || count != 0 {
				t.Fatalf("status = %d, 行数 = %d; want 400, 0（本文: %s）", rec.Code, count, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), tc.field) {
				t.Errorf("どの項目の誤りか本文で分からない: %s", rec.Body.String())
			}
		})
	}
}

func TestScheduleUpdate_ValidatesInputMySQL(t *testing.T) {
	db := openScheduleMySQL(t)
	e := newScheduleMySQLEcho(db)
	for _, tc := range scheduleInputCases {
		t.Run(tc.name, func(t *testing.T) {
			db.Exec("DELETE FROM schedule_events")
			orig := models.ScheduleEvent{UserID: 1, CompanyName: "元の会社", Stage: models.StageFirst, Title: "元のタイトル",
				ScheduledAt: time.Now().Add(time.Hour).Truncate(time.Millisecond)}
			if err := db.Create(&orig).Error; err != nil {
				t.Fatal(err)
			}
			rec := sendSchedule(t, e, http.MethodPut, fmt.Sprintf("/api/schedule/%d", orig.ID), map[string]any{tc.field: tc.value})

			var got models.ScheduleEvent
			db.First(&got, orig.ID)
			if tc.wantValid {
				if rec.Code != http.StatusOK {
					t.Fatalf("status = %d, want 200（本文: %s）", rec.Code, rec.Body.String())
				}
				// 送った値が保存されている（会社名は前後の空白を除いて）
				saved := map[string]string{"company_name": got.CompanyName, "title": got.Title, "stage": string(got.Stage), "notes": got.Notes}[tc.field]
				want := tc.value
				if tc.field == "company_name" {
					want = strings.TrimSpace(tc.value)
				}
				if saved != want {
					t.Errorf("%s が保存されていない: got %d 文字, want %d 文字（先頭: %.20q）", tc.field, len([]rune(saved)), len([]rune(want)), saved)
				}
				return
			}
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400（本文: %s）", rec.Code, rec.Body.String())
			}
			if got.CompanyName != orig.CompanyName || got.Stage != orig.Stage || got.Title != orig.Title {
				t.Errorf("400 なのに値が変わった: %+v", got)
			}
		})
	}

	// 送っていない項目は検査しない。今の段階が一覧に無い古い予定でも、他の項目は直せる。
	t.Run("一覧に無い段階のままの予定でも、タイトルだけなら直せる", func(t *testing.T) {
		db.Exec("DELETE FROM schedule_events")
		old := models.ScheduleEvent{UserID: 1, CompanyName: "古い会社", Stage: "es", ScheduledAt: time.Now()}
		if err := db.Create(&old).Error; err != nil {
			t.Fatal(err)
		}
		rec := sendSchedule(t, e, http.MethodPut, fmt.Sprintf("/api/schedule/%d", old.ID), map[string]any{"title": "新しいタイトル"})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200（本文: %s）", rec.Code, rec.Body.String())
		}
	})

	// 編集画面はフォーム全体（今の段階を含む）を送る。段階を変えていなければ、一覧外でも保存できる。
	t.Run("一覧に無い段階のまま、フォーム全体を送ってタイトルを直せる", func(t *testing.T) {
		db.Exec("DELETE FROM schedule_events")
		old := models.ScheduleEvent{UserID: 1, CompanyName: "古い会社", Stage: "es", Title: "古いタイトル", ScheduledAt: time.Now()}
		if err := db.Create(&old).Error; err != nil {
			t.Fatal(err)
		}
		rec := sendSchedule(t, e, http.MethodPut, fmt.Sprintf("/api/schedule/%d", old.ID), map[string]any{
			"company_name": "古い会社", "stage": "es", "title": "新しいタイトル", "notes": "",
			"scheduled_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200（本文: %s）", rec.Code, rec.Body.String())
		}
		var got models.ScheduleEvent
		db.First(&got, old.ID)
		if got.Title != "新しいタイトル" || got.Stage != "es" {
			t.Errorf("保存された値が想定と違う: title=%q stage=%q", got.Title, got.Stage)
		}
	})

	t.Run("一覧に無い段階から、別の一覧に無い段階へは変えられない", func(t *testing.T) {
		db.Exec("DELETE FROM schedule_events")
		old := models.ScheduleEvent{UserID: 1, CompanyName: "古い会社", Stage: "es", ScheduledAt: time.Now()}
		if err := db.Create(&old).Error; err != nil {
			t.Fatal(err)
		}
		rec := sendSchedule(t, e, http.MethodPut, fmt.Sprintf("/api/schedule/%d", old.ID), map[string]any{"stage": "web_test"})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400（本文: %s）", rec.Code, rec.Body.String())
		}
	})
}

package routes_test

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/labstack/echo/v4"
	gormMySQL "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/routes"
	adminservices "Backend/internal/services/admin"
	"Backend/internal/services/organization"
	"Backend/internal/services/school"
)

// SOCAIAGENT-973: 一覧 API の limit は、100 を超えたら 100 で頭打ちにする（既定値に戻さない）。
// 較正の履歴には上限が無かったので付けた。監査ログだけは今までどおり 200 まで取れ、超えたら 200 で頭打ち。
// 実際の MySQL に上限より多い行を入れ、本物の管理者認証・認可を通るルートで、返る件数を確かめる。

func openListLimitMySQL(t *testing.T) *gorm.DB {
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
	name := fmt.Sprintf("list_limit_973_%x", suffix)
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
	// テスト用の使い捨てデータベースにだけ、モデルどおりの表を作る（本番のスキーマ変更ではない）
	if err := db.AutoMigrate(&models.User{}, &models.Organization{}, &models.OrganizationMembership{}, &models.School{},
		&models.AdminSchoolMembership{}, &models.SchoolSAMLConfig{}, &models.AuditLog{}, &models.ScoreCalibrationWeight{}); err != nil {
		t.Fatalf("表の作成: %v", err)
	}
	return db
}

func seedListLimitRows(t *testing.T, db *gorm.DB) models.User {
	t.Helper()
	const n = 150
	admin := models.User{OrganizationID: 1, Email: "platform-admin@example.com", Name: "管理者", IsAdmin: true}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	users := make([]models.User, n)
	orgs := make([]models.Organization, n)
	schools := make([]models.School, n)
	weights := make([]models.ScoreCalibrationWeight, n)
	for i := range n {
		users[i] = models.User{OrganizationID: 1, Email: fmt.Sprintf("u%03d@example.com", i), Name: "学生", Role: models.UserRoleStudent}
		orgs[i] = models.Organization{Name: "学園", Slug: fmt.Sprintf("org-%03d", i)}
		schools[i] = models.School{OrganizationID: 1, Name: fmt.Sprintf("学校%03d", i)}
		weights[i] = models.ScoreCalibrationWeight{Category: fmt.Sprintf("cat%03d", i), Version: 1}
	}
	logs := make([]models.AuditLog, 250)
	for i := range logs {
		logs[i] = models.AuditLog{ActorEmail: admin.Email, Action: "test", TargetType: "user"}
	}
	for _, rows := range []any{&users, &orgs, &schools, &weights, &logs} {
		if err := db.CreateInBatches(rows, 100).Error; err != nil {
			t.Fatal(err)
		}
	}
	return admin
}

func TestAdminListLimit_CapsAt100MySQL(t *testing.T) {
	db := openListLimitMySQL(t)
	admin := seedListLimitRows(t, db)

	userRepo := repositories.NewUserRepository(db)
	schools := school.NewSchoolService(repositories.NewSchoolRepository(db), userRepo)
	audit := adminservices.NewAuditLogService(repositories.NewAuditLogRepository(db))
	e := echo.New()
	e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
	routes.SetupAdminRoutes(
		e.Group("/api"),
		nil, nil, nil, admincontrollers.NewAdminUserController(userRepo, audit),
		admincontrollers.NewAdminOrganizationController(organization.NewOrganizationService(repositories.NewOrganizationRepository(db))),
		admincontrollers.NewAdminSchoolController(schools), nil,
		nil, admincontrollers.NewAdminAuditController(audit), nil, nil, nil, nil, nil, nil,
		admincontrollers.NewAdminScoreValidationController(adminservices.NewScoreValidationService(repositories.NewScoreValidationRepository(db))),
		nil, nil, nil, nil, nil, nil,
		nil, nil,
		userRepo, schools,
		classificationAdminSecret,
		nil,
		nil,
	)

	cases := []struct {
		name, target, key string
		want              int
	}{
		{"ユーザー一覧（limit=150）", "/api/admin/users?limit=150", "users", 100},
		{"組織一覧（limit=150）", "/api/admin/organizations?limit=150", "organizations", 100},
		{"学校一覧（limit=150）", "/api/admin/schools?limit=150", "schools", 100},
		{"較正の履歴（limit=1000000）", "/api/admin/score-validation/calibration/history?limit=1000000", "history", 100},
		{"監査ログは 200 で頭打ち（limit=300）", "/api/admin/audit-logs?limit=300", "logs", 200},
		// 未指定は今の既定値のまま
		{"ユーザー一覧（未指定は 25）", "/api/admin/users", "users", 25},
		{"較正の履歴（未指定は 10）", "/api/admin/score-validation/calibration/history", "history", 10},
		{"監査ログ（未指定は 50）", "/api/admin/audit-logs", "logs", 50},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			req.Header.Set("X-Admin-Email", admin.Email)
			req.Header.Set("X-Admin-Token", middleware.GenerateAdminToken(admin.ID, admin.Email, classificationAdminSecret))
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d（本文: %s）", rec.Code, rec.Body.String())
			}
			var body map[string]json.RawMessage
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			var items []json.RawMessage
			if err := json.Unmarshal(body[tc.key], &items); err != nil {
				t.Fatalf("%s が配列でない: %s", tc.key, rec.Body.String())
			}
			if len(items) != tc.want {
				t.Errorf("返った件数 = %d, want %d", len(items), tc.want)
			}
		})
	}
}

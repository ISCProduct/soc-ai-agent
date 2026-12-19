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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gormMySQL "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/routes"
	adminservices "Backend/internal/services/admin"
	"Backend/internal/services/school"
)

// SOCAIAGENT-956: 管理画面の求人作成はシステム管理者専用にし、入力は企業ポータルの求人作成と同じ検証を通す。
// 実際の MySQL と、本物の管理者認証・認可を通るルートで確かめる（ハンドラを直接呼ばない）。

func openJobCreateMySQL(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN が未設定のため、MySQL回帰テストをスキップします")
	}
	cfg, err := mysqlDriver.ParseDSN(dsn)
	require.NoError(t, err)
	cfg.DBName = ""
	adminDB, err := sql.Open("mysql", cfg.FormatDSN())
	require.NoError(t, err)
	suffix := make([]byte, 6)
	_, _ = rand.Read(suffix)
	name := fmt.Sprintf("job_create_956_%x", suffix)
	_, err = adminDB.Exec("CREATE DATABASE `" + name + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = adminDB.Exec("DROP DATABASE `" + name + "`")
		_ = adminDB.Close()
	})
	cfg.DBName = name
	cfg.ParseTime = true
	db, err := gorm.Open(gormMySQL.Open(cfg.FormatDSN()), &gorm.Config{
		Logger:                                   logger.Default.LogMode(logger.Silent),
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	require.NoError(t, err)
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	// テスト用の使い捨てデータベースにだけ、モデルどおりの表を作る（本番のスキーマ変更ではない）
	require.NoError(t, db.AutoMigrate(&models.User{}, &models.School{}, &models.AdminSchoolMembership{},
		&models.Company{}, &models.CompanyJobPosition{}, &models.JobCategory{}, &models.AuditLog{}))
	return db
}

func TestAdminJobCreate_PlatformOnlyAndValidatedMySQL(t *testing.T) {
	db := openJobCreateMySQL(t)

	sch := models.School{OrganizationID: 1, Name: "学校"}
	require.NoError(t, db.Create(&sch).Error)
	platformAdmin := models.User{OrganizationID: 1, Email: "platform@example.com", Name: "システム管理者", IsAdmin: true}
	schoolAdmin := models.User{OrganizationID: 1, Email: "teacher@example.com", Name: "教員", IsAdmin: true}
	staff := models.User{OrganizationID: 1, Email: "staff@example.com", Name: "職員", Role: models.UserRoleStaff}
	for _, u := range []*models.User{&platformAdmin, &schoolAdmin, &staff} {
		require.NoError(t, db.Create(u).Error)
	}
	for _, u := range []models.User{schoolAdmin, staff} {
		require.NoError(t, db.Create(&models.AdminSchoolMembership{UserID: u.ID, SchoolID: sch.ID}).Error)
	}
	company := models.Company{Name: "公開済みの企業", DataStatus: "published", IsActive: true}
	require.NoError(t, db.Create(&company).Error)
	existing := models.CompanyJobPosition{CompanyID: company.ID, Title: "既存の求人", JobCategoryID: 1, DataStatus: "published", IsActive: true}
	require.NoError(t, db.Create(&existing).Error)

	userRepo := repositories.NewUserRepository(db)
	schools := school.NewSchoolService(repositories.NewSchoolRepository(db), userRepo)
	audit := adminservices.NewAuditLogService(repositories.NewAuditLogRepository(db))
	jobs := admincontrollers.NewAdminJobController(repositories.NewCompanyRepository(db), repositories.NewJobCategoryRepository(db),
		repositories.NewGraduateEmploymentRepository(db), audit)
	e := echo.New()
	e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
	routes.SetupAdminRoutes(
		e.Group("/api"),
		nil, nil, jobs, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil,
		nil, nil, nil,
		userRepo, schools,
		classificationAdminSecret,
		nil,
		nil,
	)

	post := func(t *testing.T, as models.User, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		b, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/api/admin/job-positions", strings.NewReader(string(b)))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		req.Header.Set("X-Admin-Email", as.Email)
		req.Header.Set("X-Admin-Token", middleware.GenerateAdminToken(as.ID, as.Email, classificationAdminSecret))
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	valid := func() map[string]any {
		return map[string]any{"company_id": company.ID, "job_category_id": 1, "title": "バックエンドエンジニア", "min_salary": 400, "max_salary": 600}
	}
	countJobs := func(t *testing.T) int64 {
		t.Helper()
		var n int64
		require.NoError(t, db.Model(&models.CompanyJobPosition{}).Count(&n).Error)
		return n
	}

	t.Run("職員・教員は403で作られない", func(t *testing.T) {
		for _, u := range []models.User{staff, schoolAdmin} {
			before := countJobs(t)
			rec := post(t, u, valid())
			assert.Equal(t, http.StatusForbidden, rec.Code, "%s: %s", u.Name, rec.Body.String())
			assert.Equal(t, before, countJobs(t), u.Name)
		}
	})

	t.Run("システム管理者は作れて、公開状態は企業から引き継ぐ", func(t *testing.T) {
		rec := post(t, platformAdmin, valid())
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var got models.CompanyJobPosition
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
		var saved models.CompanyJobPosition
		require.NoError(t, db.First(&saved, got.ID).Error)
		assert.Equal(t, "published", saved.DataStatus)
		assert.True(t, saved.IsActive)
		assert.Equal(t, 400, saved.MinSalary)
		assert.Equal(t, 600, saved.MaxSalary)

		var logs int64
		require.NoError(t, db.Model(&models.AuditLog{}).Where("action = ? AND target_id = ?", "job_position.create", saved.ID).Count(&logs).Error)
		assert.EqualValues(t, 1, logs, "監査ログ job_position.create は今どおり残る")
	})

	t.Run("本文の id・公開状態は無視して新しく作る", func(t *testing.T) {
		body := valid()
		body["id"] = existing.ID
		body["data_status"] = "draft"
		body["is_active"] = false
		rec := post(t, platformAdmin, body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var got models.CompanyJobPosition
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
		assert.NotEqual(t, existing.ID, got.ID)
		var saved models.CompanyJobPosition
		require.NoError(t, db.First(&saved, got.ID).Error)
		assert.Equal(t, "published", saved.DataStatus)
		assert.True(t, saved.IsActive)
		var kept models.CompanyJobPosition
		require.NoError(t, db.First(&kept, existing.ID).Error)
		assert.Equal(t, "既存の求人", kept.Title, "既存の求人は書き換わらない")
	})

	t.Run("不正な入力は企業ポータルと同じ理由で400", func(t *testing.T) {
		cases := []struct {
			name    string
			edit    func(map[string]any)
			wantMsg string
		}{
			{"最低年収が負", func(b map[string]any) { b["min_salary"] = -1 }, "年収に負の値は指定できません"},
			{"最高年収が負", func(b map[string]any) { b["max_salary"] = -1; b["min_salary"] = 0 }, "年収に負の値は指定できません"},
			{"最低＞最高", func(b map[string]any) { b["min_salary"] = 700 }, "最低年収が最高年収を上回っています"},
			{"職種名が256文字", func(b map[string]any) { b["title"] = strings.Repeat("あ", 256) }, "職種名が長すぎます"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				before := countJobs(t)
				body := valid()
				tc.edit(body)
				rec := post(t, platformAdmin, body)
				assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
				assert.Contains(t, rec.Body.String(), tc.wantMsg)
				assert.Equal(t, before, countJobs(t))
			})
		}
	})

	t.Run("職種名は255文字まで作れる", func(t *testing.T) {
		body := valid()
		body["title"] = strings.Repeat("あ", 255)
		rec := post(t, platformAdmin, body)
		assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	})
}

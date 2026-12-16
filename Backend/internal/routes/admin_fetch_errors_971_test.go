package routes_test

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/labstack/echo/v4"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/domain/repository"
	"Backend/internal/companyfetch"
	admincontrollers "Backend/internal/controllers/admin"
	companycontrollers "Backend/internal/controllers/company"
	"Backend/internal/controllers/httpapi"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/repositories"
	"Backend/internal/routes"
	adminservices "Backend/internal/services/admin"
	"Backend/internal/services/company"
	"Backend/internal/services/diagnosis"
	"Backend/internal/services/school"
)

// SOCAIAGENT-971: 企業情報の取得系 API は、失敗を共通のエラーハンドラ（httpapi.InternalError）に通す。
// 検索予算の超過は 429、AI のタイムアウトは 504、それ以外は 500 を日本語の固定文言で返し、
// 内部のエラー文を本文に出さない。実際のルート（管理者認証・platform の認可込み）に載せ、
// 依存のリポジトリに %w で包んだエラーを返させて確かめる。

// internalDetail は「それ以外の失敗」のエラー文。本文に出てはいけない内部の情報の代わり。
const internalDetail = "dial tcp 10.0.0.5:3306: secret-internal-detail"

// failingCompanyRepo は、取得系 API が最初に読むメソッドで err を返す。
type failingCompanyRepo struct {
	repository.CompanyRepository
	err error
}

func (r *failingCompanyRepo) FindByID(uint) (*models.Company, error) { return nil, r.err }
func (r *failingCompanyRepo) CountL1Coverage(time.Duration) (*models.L1CoverageStats, error) {
	return nil, r.err
}
func (r *failingCompanyRepo) ListPublishedL1WarmCandidates(int, time.Duration) ([]models.CompanyL1WarmRow, error) {
	return nil, r.err
}
func (r *failingCompanyRepo) ListActiveMissingFetchCandidates(int, bool) ([]models.Company, error) {
	return nil, r.err
}

type failingEntryRepo struct {
	repository.CompanyEntryRepository
	err error
}

func (r *failingEntryRepo) FindSubmission(uint) (*models.CompanyEntrySubmission, error) {
	return nil, r.err
}

// fetchErrorRoute は、err を返す依存で組んだ実際のルートへの1リクエスト。
type fetchErrorRoute struct {
	name, method, target, body string
	// register は err を返す依存でコントローラーを作り、本番と同じミドルウェアでルートを載せる。
	register func(api *echo.Group, userRepo *repositories.UserRepository, schools *school.SchoolService, err error)
}

// unusedAIClient は呼ばれない（リポジトリが先に失敗する）AI クライアント。取得サービスを組むのに要る。
func unusedAIClient() *openai.Client {
	return openai.NewWithBaseURL("http://127.0.0.1:1", "test-model")
}

func adminCompanyRoutes(api *echo.Group, userRepo *repositories.UserRepository, schools *school.SchoolService, err error) {
	ctrl := admincontrollers.NewAdminCompanyController(&failingCompanyRepo{err: err}, nil, nil, unusedAIClient())
	setupAdminRoutesWith(api, userRepo, schools, ctrl, nil, nil)
}

func setupAdminRoutesWith(api *echo.Group, userRepo *repositories.UserRepository, schools *school.SchoolService,
	companyCtrl *admincontrollers.AdminCompanyController, graphCtrl *admincontrollers.AdminCompanyGraphController,
	diagnosisCtrl *admincontrollers.AdminDiagnosisQualityController) {
	routes.SetupAdminRoutes(
		api,
		companyCtrl, nil, nil, nil, nil, nil, nil,
		nil, nil, graphCtrl, nil, nil, nil, nil, nil,
		nil, diagnosisCtrl, nil, nil, nil, nil, nil,
		nil, nil,
		userRepo, schools,
		classificationAdminSecret,
		nil,
		nil,
	)
}

func fetchErrorRoutes() []fetchErrorRoute {
	return []fetchErrorRoute{
		{name: "求人の取得", method: http.MethodPost, target: "/api/admin/companies/1/fetch-jobs", register: adminCompanyRoutes},
		{name: "ペルソナの取得", method: http.MethodPost, target: "/api/admin/companies/1/fetch-persona", register: adminCompanyRoutes},
		{name: "L1 の充足状況", method: http.MethodGet, target: "/api/admin/companies/l1-coverage", register: adminCompanyRoutes},
		{name: "L1 の事前取得", method: http.MethodPost, target: "/api/admin/companies/warm-l1", body: `{"limit":1}`, register: adminCompanyRoutes},
		{name: "不足項目の一括取得", method: http.MethodPost, target: "/api/admin/companies/fetch-missing-batch", body: `{"limit":1}`, register: adminCompanyRoutes},
		{name: "企業関係の取得（取得サービス経由）", method: http.MethodPost, target: "/api/admin/company-graph/enrich-relations", body: `{"company_id":1}`,
			register: func(api *echo.Group, userRepo *repositories.UserRepository, schools *school.SchoolService, err error) {
				repo := &failingCompanyRepo{err: err}
				ctrl := admincontrollers.NewAdminCompanyGraphController(nil, repo, nil, nil, unusedAIClient())
				ctrl.SetRelationsFetcher(company.NewCompanyRelationsFetcher(repo, nil, unusedAIClient()))
				setupAdminRoutesWith(api, userRepo, schools, nil, ctrl, nil)
			}},
		{name: "企業エントリのメール再送", method: http.MethodPost, target: "/api/admin/company-entry-submissions/1/resend-email",
			register: func(api *echo.Group, userRepo *repositories.UserRepository, _ *school.SchoolService, err error) {
				ctrl := companycontrollers.NewCompanyEntryController(company.NewCompanyEntryService(&failingEntryRepo{err: err}, nil, nil, nil))
				// cmd/server/main.go と同じミドルウェアで載せる
				api.POST("/admin/company-entry-submissions/:id/resend-email", ctrl.ResendEmail,
					routes.EchoAdminAuth(userRepo, classificationAdminSecret), routes.EchoRequireAdmin())
			}},
	}
}

// newFetchErrorEcho は本番と同じエラーハンドラで echo を作り、route を err を返す依存で載せる。
func newFetchErrorEcho(t *testing.T, route fetchErrorRoute, err error) (*echo.Echo, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, mockErr := sqlmock.New()
	if mockErr != nil {
		t.Fatal(mockErr)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, openErr := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if openErr != nil {
		t.Fatal(openErr)
	}
	schools := school.NewSchoolService(&fakeSchoolRepo{}, nil)
	e := echo.New()
	e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
	route.register(e.Group("/api"), repositories.NewUserRepository(db), schools, err)
	return e, mock
}

// doAsPlatformAdmin は担当校を持たない管理者（platform）として叩く。
func doAsPlatformAdmin(t *testing.T, e *echo.Echo, mock sqlmock.Sqlmock, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	p := pAdminNoSchool
	mock.ExpectQuery("SELECT \\* FROM `users` WHERE email = \\?").
		WithArgs(p.email, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "email", "name", "is_admin", "is_guest", "role"}).
			AddRow(p.id, p.email, "テスト", true, false, ""))
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	req.Header.Set("X-Admin-Email", p.email)
	req.Header.Set("X-Admin-Token", middleware.GenerateAdminToken(p.id, p.email, classificationAdminSecret))
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("管理者認証の問い合わせが期待どおりでない: %v", err)
	}
	return rec
}

type errorBody struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func TestAdminFetchAPIs_MapAIErrors(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		wantCode int
		wantAPI  string
	}{
		{"検索予算の超過は 429", fmt.Errorf("fetch jobs: %w", companyfetch.ErrSearchBudgetExceeded), http.StatusTooManyRequests, httpapi.ErrCodeTooManyRequests},
		{"AI のタイムアウトは 504", fmt.Errorf("fetch jobs: %w", openai.ErrAICallTimeout), http.StatusGatewayTimeout, httpapi.ErrCodeGatewayTimeout},
		{"それ以外は 500", errors.New(internalDetail), http.StatusInternalServerError, httpapi.ErrCodeInternalError},
	}
	for _, route := range fetchErrorRoutes() {
		for _, tc := range cases {
			t.Run(route.name+"/"+tc.name, func(t *testing.T) {
				e, mock := newFetchErrorEcho(t, route, tc.err)
				rec := doAsPlatformAdmin(t, e, mock, route.method, route.target, route.body)

				if rec.Code != tc.wantCode {
					t.Fatalf("status = %d, want %d（本文: %s）", rec.Code, tc.wantCode, rec.Body.String())
				}
				var got errorBody
				if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
					t.Fatalf("本文が JSON でない: %s", rec.Body.String())
				}
				if got.Code != tc.wantAPI {
					t.Errorf("code = %q, want %q", got.Code, tc.wantAPI)
				}
				if !containsJapanese(got.Error) {
					t.Errorf("本文の文言が日本語でない: %q", got.Error)
				}
				if strings.Contains(rec.Body.String(), "secret-internal-detail") ||
					strings.Contains(rec.Body.String(), "budget") || strings.Contains(rec.Body.String(), "timeout") {
					t.Errorf("本文に内部のエラー文が出ている: %s", rec.Body.String())
				}
			})
		}
	}
}

// relationsWithoutFetcherRoute は、取得サービスを付けずに AI を直に呼ぶ経路の企業関係の取得
// （会社は companyRepo.FindByID で読む）。
func relationsWithoutFetcherRoute() fetchErrorRoute {
	return fetchErrorRoute{name: "企業関係の取得（AI 直呼び）", method: http.MethodPost, target: "/api/admin/company-graph/enrich-relations", body: `{"company_id":1}`,
		register: func(api *echo.Group, userRepo *repositories.UserRepository, schools *school.SchoolService, err error) {
			ctrl := admincontrollers.NewAdminCompanyGraphController(nil, &failingCompanyRepo{err: err}, nil, nil, unusedAIClient())
			setupAdminRoutesWith(api, userRepo, schools, nil, ctrl, nil)
		}}
}

// routeNamed は fetchErrorRoutes から名前で1つ選ぶ（並びが変わっても対象がずれないように）。
func routeNamed(t *testing.T, name string) fetchErrorRoute {
	t.Helper()
	for _, r := range fetchErrorRoutes() {
		if r.name == name {
			return r
		}
	}
	t.Fatalf("ルート %q が無い", name)
	return fetchErrorRoute{}
}

// 会社が無いときは 404（企業関係の取得は、この PR で 500 から 404 に変わった）。
func TestAdminFetchAPIs_CompanyNotFoundIs404(t *testing.T) {
	targets := []fetchErrorRoute{
		routeNamed(t, "求人の取得"),
		routeNamed(t, "ペルソナの取得"),
		routeNamed(t, "企業関係の取得（取得サービス経由）"),
		relationsWithoutFetcherRoute(),
	}
	for _, route := range targets {
		t.Run(route.name, func(t *testing.T) {
			e, mock := newFetchErrorEcho(t, route, fmt.Errorf("会社が見つかりません: %w", repository.ErrNotFound))
			if rec := doAsPlatformAdmin(t, e, mock, route.method, route.target, route.body); rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404（本文: %s）", rec.Code, rec.Body.String())
			}
		})
	}
}

// AI 直呼びの企業関係の取得で、会社を読むときの DB 障害は 500（この PR で 404 から 500 に変わった）。
// 本文は日本語の固定文言で、DB のエラー文は出さない。
func TestAdminEnrichRelationsWithoutFetcher_DBFailureIs500(t *testing.T) {
	route := relationsWithoutFetcherRoute()
	e, mock := newFetchErrorEcho(t, route, errors.New(internalDetail))
	rec := doAsPlatformAdmin(t, e, mock, route.method, route.target, route.body)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500（本文: %s）", rec.Code, rec.Body.String())
	}
	var got errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("本文が JSON でない: %s", rec.Body.String())
	}
	if got.Code != httpapi.ErrCodeInternalError || !containsJapanese(got.Error) || strings.Contains(rec.Body.String(), "secret-internal-detail") {
		t.Errorf("本文が想定と違う: %s", rec.Body.String())
	}
}

// ベクトルDB（RAG）に届かないときは 502 のまま、本文は日本語の固定文言にする（内部のエラー文を出さない）。
func TestAdminVectorAPIs_RAGFailureIsJapanese502(t *testing.T) {
	// 閉じたサーバーの URL。接続は必ず失敗する。
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	t.Setenv("RAG_REVIEW_URL", closed.URL)

	for _, tc := range []struct{ method, target, body string }{
		{http.MethodGet, "/api/admin/vector/status", ""},
		{http.MethodPost, "/api/admin/vector/reembed", `{}`},
	} {
		t.Run(tc.target, func(t *testing.T) {
			route := fetchErrorRoute{register: func(api *echo.Group, userRepo *repositories.UserRepository, schools *school.SchoolService, _ error) {
				vector := admincontrollers.NewAdminVectorController(adminservices.NewAdminVectorService())
				routes.SetupAdminRoutes(
					api,
					nil, nil, nil, nil, nil, nil, nil,
					nil, nil, nil, nil, nil, nil, nil, nil,
					nil, nil, nil, nil, vector, nil, nil,
					nil, nil,
					userRepo, schools,
					classificationAdminSecret,
					nil,
					nil,
				)
			}}
			e, mock := newFetchErrorEcho(t, route, nil)
			rec := doAsPlatformAdmin(t, e, mock, tc.method, tc.target, tc.body)
			if rec.Code != http.StatusBadGateway {
				t.Fatalf("status = %d, want 502（本文: %s）", rec.Code, rec.Body.String())
			}
			var got errorBody
			_ = json.Unmarshal(rec.Body.Bytes(), &got)
			if got.Code != httpapi.ErrCodeBadGateway || !containsJapanese(got.Error) {
				t.Errorf("本文 = %s, want BAD_GATEWAY と日本語の文言", rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "127.0.0.1") || strings.Contains(rec.Body.String(), "connect") {
				t.Errorf("本文に内部のエラー文が出ている: %s", rec.Body.String())
			}
		})
	}
}

func containsJapanese(s string) bool {
	for _, r := range s {
		if r >= 0x3040 && r <= 0x30ff || r >= 0x4e00 && r <= 0x9fff {
			return true
		}
	}
	return false
}

// 診断品質の取得は、DB のエラーでも 500 と日本語の固定文言を返し、DB のエラー文を本文に出さない。
// 実際の MySQL で、表が無い（DB 障害の代わり）ときの応答を確かめる。見つからないときは、これまでどおり 404。
func TestAdminDiagnosisQuality_DBErrorIsInternalMySQL(t *testing.T) {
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
	name := fmt.Sprintf("diag_quality_971_%x", suffix)
	if _, err := admin.Exec("CREATE DATABASE `" + name + "`"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec("DROP DATABASE `" + name + "`")
		_ = admin.Close()
	})
	cfg.DBName = name
	cfg.ParseTime = true
	db, err := gorm.Open(mysql.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })

	route := fetchErrorRoute{register: func(api *echo.Group, userRepo *repositories.UserRepository, schools *school.SchoolService, _ error) {
		svc := diagnosis.NewQualityService(repositories.NewDiagnosisQualityRepository(db), nil, nil, nil, nil)
		setupAdminRoutesWith(api, userRepo, schools, nil, nil, admincontrollers.NewAdminDiagnosisQualityController(svc))
	}}

	for _, target := range []string{
		"/api/admin/diagnosis-quality?limit=10",
		"/api/admin/diagnosis-quality?user_id=1&session_id=s1",
	} {
		t.Run("表が無い/"+target, func(t *testing.T) {
			e, mock := newFetchErrorEcho(t, route, nil)
			rec := doAsPlatformAdmin(t, e, mock, http.MethodGet, target, "")
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500（本文: %s）", rec.Code, rec.Body.String())
			}
			var got errorBody
			_ = json.Unmarshal(rec.Body.Bytes(), &got)
			if got.Error != httpapi.InternalServerErrorMessage || got.Code != httpapi.ErrCodeInternalError {
				t.Errorf("本文 = %s, want 内部エラーの固定文言", rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "Error 1146") || strings.Contains(rec.Body.String(), "doesn't exist") {
				t.Errorf("本文に DB のエラー文が出ている: %s", rec.Body.String())
			}
		})
	}

	if err := db.Exec(`CREATE TABLE diagnosis_quality_reports (
		id bigint unsigned NOT NULL AUTO_INCREMENT, user_id bigint unsigned NOT NULL, session_id varchar(255) NOT NULL,
		created_at datetime(3) NULL, updated_at datetime(3) NULL, PRIMARY KEY (id))`).Error; err != nil {
		t.Fatal(err)
	}
	t.Run("見つからないときは 404", func(t *testing.T) {
		e, mock := newFetchErrorEcho(t, route, nil)
		rec := doAsPlatformAdmin(t, e, mock, http.MethodGet, "/api/admin/diagnosis-quality?user_id=1&session_id=none", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404（本文: %s）", rec.Code, rec.Body.String())
		}
	})
}

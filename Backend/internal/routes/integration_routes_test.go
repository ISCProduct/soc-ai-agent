package routes_test

// SOCAIAGENT-857 学校向け外部 API と認証情報の管理 API の認可テスト。
// 本物のルート登録（SetupIntegrationRoutes）と認証ミドルウェアを通し、
// グループ外への登録・権限判定の削除・学生トークンとの混用で落ちるようにする。
// 値はすべて合成値。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	admincontrollers "Backend/internal/controllers/admin"
	integrationcontrollers "Backend/internal/controllers/integration"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/routes"
	"Backend/internal/services/integration"
	"Backend/internal/services/integration/integrationtest"
	"Backend/internal/services/school"

	"github.com/labstack/echo/v4"
)

const (
	testIntegrationSecret = "test-integration-token-secret"
	testStudentSecret     = "test-student-secret"
	testAdminSecret       = "test-admin-secret"
)

type auditEntry struct {
	action   string
	targetID uint
	metadata map[string]any
}

type fakeAudit struct{ entries []auditEntry }

func (f *fakeAudit) Record(_, action, _ string, targetID uint, metadata map[string]any) {
	f.entries = append(f.entries, auditEntry{action: action, targetID: targetID, metadata: metadata})
}

type integrationFixture struct {
	e       *echo.Echo
	repo    *integrationtest.FakeRepo
	svc     *integration.Service
	audit   *fakeAudit
	reached *integration.Principal
}

// newIntegrationFixture は本物のルート登録で Echo を組む。
// 学生 API の代表として EchoUserAuth の下に /api/student-probe を置き、外部 API の後段の
// principal を見る /api/integrations/v1/probe を置く（学校の決定を確かめるため）。
func newIntegrationFixture(t *testing.T, enabled bool, assigned map[uint][]models.School) *integrationFixture {
	t.Helper()
	repo := integrationtest.NewFakeRepo()
	repo.Companies = []models.Company{{ID: 1, Name: "合成株式会社", CorporateNumber: "1234567890123"}}
	svc := integration.NewService(repo, testIntegrationSecret)
	schools := school.NewSchoolService(&fakeSchoolRepo{assigned: assigned}, nil)
	audit := &fakeAudit{}
	userRepo, mock := newAdminAuthUserRepo(t)
	f := &integrationFixture{e: echo.New(), repo: repo, svc: svc, audit: audit}

	api := f.e.Group("/api")
	routes.SetupIntegrationRoutes(api, enabled, svc,
		integrationcontrollers.NewController(svc),
		admincontrollers.NewAdminIntegrationClientController(svc, schools, audit),
		userRepo, testAdminSecret)
	api.GET("/student-probe", func(c echo.Context) error { return c.NoContent(http.StatusOK) }, routes.EchoUserAuth(testStudentSecret, nil))
	api.GET("/integrations/v1/probe", func(c echo.Context) error {
		f.reached, _ = integration.PrincipalFrom(c.Request().Context())
		return c.NoContent(http.StatusOK)
	}, routes.EchoIntegrationAuth(svc))

	// 管理 API の利用者: 1=システム管理者（担当校なし） 2=職員（担当校5） 3=職員（担当校なし）
	for _, u := range []struct {
		id      uint
		email   string
		isAdmin bool
		role    string
	}{{1, "platform@example.com", true, "student"}, {2, "staff5@example.com", false, "staff"}, {3, "staff0@example.com", false, "staff"}} {
		for range 10 {
			expectAdminAuthUser(mock, u.id, u.email, u.isAdmin, u.role)
		}
	}
	mock.MatchExpectationsInOrder(false)
	return f
}

func (f *integrationFixture) issue(t *testing.T, schoolID uint, kind string, scopes ...string) *integration.Issued {
	t.Helper()
	got, err := f.svc.Issue(context.Background(), integration.IssueInput{SchoolID: schoolID, Name: "合成ポータル", Kind: kind, Scopes: scopes, CreatedBy: 1})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func (f *integrationFixture) token(t *testing.T, issued *integration.Issued) string {
	t.Helper()
	tok, _, err := f.svc.IssueToken(context.Background(), issued.Client.ClientID, issued.ClientSecret, "")
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func (f *integrationFixture) do(method, path string, headers map[string]string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.e.ServeHTTP(rec, req)
	return rec
}

func useIntegrationRateLimit(t *testing.T, max int) {
	t.Helper()
	prev := middleware.IntegrationRateLimiter
	middleware.IntegrationRateLimiter = middleware.NewRateLimiter(time.Minute, max)
	t.Cleanup(func() { middleware.IntegrationRateLimiter = prev })
}

func TestIntegrationAPIAuthorization(t *testing.T) {
	useIntegrationRateLimit(t, 1000)
	f := newIntegrationFixture(t, true, nil)
	readClient := f.issue(t, 7, models.IntegrationClientKindOAuth, integration.ScopeCompaniesRead)
	writeOnly := f.issue(t, 7, models.IntegrationClientKindOAuth, integration.ScopeExamReportsWrite)
	revoked := f.issue(t, 7, models.IntegrationClientKindOAuth, integration.ScopeCompaniesRead)
	apiKey := f.issue(t, 7, models.IntegrationClientKindAPIKey, integration.ScopeCompaniesRead)
	readToken, writeToken, revokedToken := f.token(t, readClient), f.token(t, writeOnly), f.token(t, revoked)
	if _, _, err := f.svc.Revoke(context.Background(), revoked.Client.ID); err != nil {
		t.Fatal(err)
	}
	studentJWT, err := middleware.GenerateJWT(1, "student@example.com", testStudentSecret)
	if err != nil {
		t.Fatal(err)
	}
	const companies = "/api/integrations/v1/companies?corporate_number=1234567890123"

	tests := []struct {
		name       string
		path       string
		headers    map[string]string
		wantStatus int
	}{
		{"認証なしは 401", companies, nil, http.StatusUnauthorized},
		{"学生 JWT を Bearer にしても 401", companies, map[string]string{"Authorization": "Bearer " + studentJWT}, http.StatusUnauthorized},
		{"学生 JWT の X-User-Token では通らない", companies, map[string]string{"X-User-Token": studentJWT}, http.StatusUnauthorized},
		{"停止した認証情報のトークンは期限内でも 401", companies, map[string]string{"Authorization": "Bearer " + revokedToken}, http.StatusUnauthorized},
		{"不正な API キーは 401", companies, map[string]string{"X-API-Key": apiKey.Client.ClientID + ".0000"}, http.StatusUnauthorized},
		{"権限が足りなければ 403", companies, map[string]string{"Authorization": "Bearer " + writeToken}, http.StatusForbidden},
		{"読み取り権限のトークンで 200", companies, map[string]string{"Authorization": "Bearer " + readToken}, http.StatusOK},
		{"API キーで 200", companies, map[string]string{"X-API-Key": apiKey.APIKey}, http.StatusOK},
		{"条件なしは 400", "/api/integrations/v1/companies", map[string]string{"Authorization": "Bearer " + readToken}, http.StatusBadRequest},
		{"外部 API のトークンで学生 API は 401（X-User-Token）", "/api/student-probe", map[string]string{"X-User-Token": readToken}, http.StatusUnauthorized},
		{"外部 API のトークンで学生 API は 401（Bearer）", "/api/student-probe", map[string]string{"Authorization": "Bearer " + readToken}, http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := f.do(http.MethodGet, tt.path, tt.headers, "")
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d（body=%s）", rec.Code, tt.wantStatus, rec.Body.String())
			}
		})
	}

	t.Run("会社を法人番号で引ける", func(t *testing.T) {
		rec := f.do(http.MethodGet, companies, map[string]string{"X-API-Key": apiKey.APIKey}, "")
		var body struct {
			Companies []struct {
				ID              uint   `json:"id"`
				CorporateNumber string `json:"corporate_number"`
			} `json:"companies"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Companies) != 1 || body.Companies[0].ID != 1 {
			t.Fatalf("body = %s", rec.Body.String())
		}
	})

	t.Run("学校はクエリではなく認証情報から決まる", func(t *testing.T) {
		rec := f.do(http.MethodGet, "/api/integrations/v1/probe?school_id=99", map[string]string{"Authorization": "Bearer " + readToken}, "")
		if rec.Code != http.StatusOK || f.reached == nil || f.reached.SchoolID != 7 {
			t.Fatalf("status=%d principal=%+v", rec.Code, f.reached)
		}
	})
}

func TestIntegrationAPIRateLimitPerClient(t *testing.T) {
	useIntegrationRateLimit(t, 2)
	f := newIntegrationFixture(t, true, nil)
	a := f.issue(t, 7, models.IntegrationClientKindAPIKey, integration.ScopeCompaniesRead)
	b := f.issue(t, 7, models.IntegrationClientKindAPIKey, integration.ScopeCompaniesRead)
	const path = "/api/integrations/v1/companies?name=x"
	for i, want := range []int{http.StatusOK, http.StatusOK, http.StatusTooManyRequests} {
		if rec := f.do(http.MethodGet, path, map[string]string{"X-API-Key": a.APIKey}, ""); rec.Code != want {
			t.Fatalf("%d回目 status = %d, want %d", i+1, rec.Code, want)
		}
	}
	// 別のクライアントは数えない。
	if rec := f.do(http.MethodGet, path, map[string]string{"X-API-Key": b.APIKey}, ""); rec.Code != http.StatusOK {
		t.Fatalf("別クライアント status = %d", rec.Code)
	}
}

func TestIntegrationTokenEndpoint(t *testing.T) {
	useIntegrationRateLimit(t, 1000)
	f := newIntegrationFixture(t, true, nil)
	client := f.issue(t, 7, models.IntegrationClientKindOAuth, integration.ScopeCompaniesRead)
	form := func(v url.Values) string { return v.Encode() }
	formHeader := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}

	tests := []struct {
		name       string
		body       url.Values
		wantStatus int
		wantError  string
	}{
		{"発行できる", url.Values{"grant_type": {"client_credentials"}, "client_id": {client.Client.ClientID}, "client_secret": {client.ClientSecret}}, http.StatusOK, ""},
		{"grant_type が違う", url.Values{"grant_type": {"password"}, "client_id": {client.Client.ClientID}, "client_secret": {client.ClientSecret}}, http.StatusBadRequest, "unsupported_grant_type"},
		{"秘密が無い", url.Values{"grant_type": {"client_credentials"}, "client_id": {client.Client.ClientID}}, http.StatusBadRequest, "invalid_request"},
		{"秘密が違う", url.Values{"grant_type": {"client_credentials"}, "client_id": {client.Client.ClientID}, "client_secret": {"wrong"}}, http.StatusUnauthorized, "invalid_client"},
		{"許されていない権限", url.Values{"grant_type": {"client_credentials"}, "client_id": {client.Client.ClientID}, "client_secret": {client.ClientSecret}, "scope": {integration.ScopeJobPostingsWrite}}, http.StatusBadRequest, "invalid_scope"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := f.do(http.MethodPost, "/api/integrations/oauth/token", formHeader, form(tt.body))
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d（body=%s）", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("Cache-Control: no-store が無い")
			}
			var body map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if tt.wantError != "" && body["error"] != tt.wantError {
				t.Fatalf("error = %v, want %s", body["error"], tt.wantError)
			}
			if tt.wantError == "" && (body["token_type"] != "Bearer" || body["expires_in"] != float64(900)) {
				t.Fatalf("body = %v", body)
			}
		})
	}

	// 秘密がアクセスログに残らないよう、URL のクエリでは受け付けない
	t.Run("クエリの client_id と client_secret は受け付けない", func(t *testing.T) {
		q := url.Values{"grant_type": {"client_credentials"}, "client_id": {client.Client.ClientID}, "client_secret": {client.ClientSecret}}
		req := httptest.NewRequest(http.MethodPost, "/api/integrations/oauth/token?"+q.Encode(), nil)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		f.e.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400（body=%s）", rec.Code, rec.Body.String())
		}
	})

	t.Run("Basic 認証でも発行できる", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/integrations/oauth/token", strings.NewReader("grant_type=client_credentials"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetBasicAuth(client.Client.ClientID, client.ClientSecret)
		rec := httptest.NewRecorder()
		f.e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d（body=%s）", rec.Code, rec.Body.String())
		}
	})
}

func TestIntegrationAPIDisabledByFlag(t *testing.T) {
	f := newIntegrationFixture(t, false, nil)
	client := f.issue(t, 7, models.IntegrationClientKindAPIKey, integration.ScopeCompaniesRead)
	for _, tt := range []struct{ method, path string }{
		{http.MethodPost, "/api/integrations/oauth/token"},
		{http.MethodGet, "/api/integrations/v1/companies?name=x"},
	} {
		if rec := f.do(tt.method, tt.path, map[string]string{"X-API-Key": client.APIKey}, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s status = %d, want 404", tt.method, tt.path, rec.Code)
		}
	}
}

func adminHeaders(id uint, email string) map[string]string {
	return map[string]string{
		"X-Admin-Email": email,
		"X-Admin-Token": middleware.GenerateAdminToken(id, email, testAdminSecret),
		"Content-Type":  "application/json",
	}
}

func TestAdminIntegrationClientRoutes(t *testing.T) {
	assigned := map[uint][]models.School{2: {{ID: 5}}}
	platform := adminHeaders(1, "platform@example.com")
	staff5 := adminHeaders(2, "staff5@example.com")
	staff0 := adminHeaders(3, "staff0@example.com")
	const issueBody5 = `{"school_id":5,"name":"合成ポータル","kind":"oauth","scopes":["companies:read"]}`
	const issueBody6 = `{"school_id":6,"name":"合成ポータル","kind":"api_key","scopes":["companies:read"]}`

	tests := []struct {
		name       string
		method     string
		path       string // {own} は担当校5の認証情報、{other} は学校6の認証情報の ID に置き換える
		headers    map[string]string
		body       string
		wantStatus int
		wantCount  int // 一覧の件数（GET 200 のときだけ見る）
	}{
		{"未認証は 401", http.MethodGet, "/api/admin/integrations/clients", nil, "", http.StatusUnauthorized, 0},
		{"システム管理者は全校を一覧できる", http.MethodGet, "/api/admin/integrations/clients", platform, "", http.StatusOK, 2},
		{"職員は担当校だけ一覧できる", http.MethodGet, "/api/admin/integrations/clients", staff5, "", http.StatusOK, 1},
		{"担当校0件の職員の一覧は空", http.MethodGet, "/api/admin/integrations/clients", staff0, "", http.StatusOK, 0},
		{"担当外の学校を指定した一覧は 403", http.MethodGet, "/api/admin/integrations/clients?school_id=6", staff5, "", http.StatusForbidden, 0},
		{"担当校0件の職員は発行できない", http.MethodPost, "/api/admin/integrations/clients", staff0, issueBody5, http.StatusForbidden, 0},
		{"担当外の学校には発行できない", http.MethodPost, "/api/admin/integrations/clients", staff5, issueBody6, http.StatusForbidden, 0},
		{"担当校には発行できる", http.MethodPost, "/api/admin/integrations/clients", staff5, issueBody5, http.StatusCreated, 0},
		{"権限が空なら 400", http.MethodPost, "/api/admin/integrations/clients", staff5, `{"school_id":5,"name":"x","kind":"oauth","scopes":[]}`, http.StatusBadRequest, 0},
		{"担当外の認証情報は停止できない（404）", http.MethodPost, "/api/admin/integrations/clients/{other}/revoke", staff5, "", http.StatusNotFound, 0},
		{"担当校の認証情報は停止できる", http.MethodPost, "/api/admin/integrations/clients/{own}/revoke", staff5, "", http.StatusOK, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newIntegrationFixture(t, true, assigned)
			own := f.issue(t, 5, models.IntegrationClientKindOAuth, integration.ScopeCompaniesRead)
			other := f.issue(t, 6, models.IntegrationClientKindOAuth, integration.ScopeCompaniesRead)
			path := strings.NewReplacer("{own}", strconv.FormatUint(uint64(own.Client.ID), 10), "{other}", strconv.FormatUint(uint64(other.Client.ID), 10)).Replace(tt.path)

			rec := f.do(tt.method, path, tt.headers, tt.body)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d（body=%s）", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if rec.Code >= http.StatusBadRequest {
				if len(f.audit.entries) != 0 {
					t.Fatal("拒否した操作が監査ログに残っている")
				}
				if f.repo.Clients[other.Client.ClientID].Status != models.IntegrationClientStatusActive {
					t.Fatal("担当外の認証情報が停止された")
				}
				return
			}
			switch tt.method {
			case http.MethodGet:
				var body struct {
					Clients []map[string]any `json:"clients"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Clients) != tt.wantCount {
					t.Fatalf("件数 = %d, want %d（body=%s）", len(body.Clients), tt.wantCount, rec.Body.String())
				}
				if strings.Contains(rec.Body.String(), "secret") {
					t.Fatal("一覧に秘密の値・ハッシュが含まれている")
				}
			case http.MethodPost:
				if len(f.audit.entries) != 1 {
					t.Fatalf("監査ログ = %d 件, want 1", len(f.audit.entries))
				}
				var body map[string]any
				_ = json.Unmarshal(rec.Body.Bytes(), &body)
				meta, _ := json.Marshal(f.audit.entries[0].metadata)
				if secret, ok := body["client_secret"].(string); ok {
					if strings.Contains(string(meta), secret) {
						t.Fatal("監査ログに秘密の値が含まれている")
					}
					if rec.Header().Get("Cache-Control") != "no-store" {
						t.Fatal("秘密を返す応答に Cache-Control: no-store が無い")
					}
				} else if strings.HasSuffix(path, "/revoke") {
					if f.repo.Clients[own.Client.ClientID].Status != models.IntegrationClientStatusRevoked {
						t.Fatal("停止されていない")
					}
				} else {
					t.Fatalf("発行の応答に client_secret が無い: %s", rec.Body.String())
				}
			}
		})
	}
}

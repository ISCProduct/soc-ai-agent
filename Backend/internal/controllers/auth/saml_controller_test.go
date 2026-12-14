package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"Backend/domain/repository"
	"Backend/internal/middleware"
	"Backend/internal/models"
	authsvc "Backend/internal/services/auth"
	"Backend/internal/services/oauth"
	"Backend/internal/services/samlsso"

	"github.com/labstack/echo/v4"
)

func TestSAMLErrorCode(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{samlsso.ErrNotConfigured, "saml_unavailable"},
		{samlsso.ErrSchoolNotFound, "saml_unavailable"},
		{samlsso.ErrDomainNotAllowed, "saml_no_account"},
		{samlsso.ErrEmailMissing, "saml_no_account"},
		{fmt.Errorf("wrap: %w", oauth.ErrSAMLStaffNotRegistered), "saml_no_account"},
		{oauth.ErrSAMLAccountMismatch, "saml_no_account"},
		{oauth.ErrSAMLAccountWithdrawn, "saml_no_account"},
		// 署名の検証失敗・使用済みの RelayState などは、理由を見せない
		{samlsso.ErrInvalidRelayState, "auth_failed"},
		{errors.New("saml response rejected: signature"), "auth_failed"},
	}
	for _, tc := range cases {
		if got := samlErrorCode(tc.err); got != tc.want {
			t.Errorf("%v: got %q, want %q", tc.err, got, tc.want)
		}
	}
}

type samlCfgRepoStub struct{ saved *models.SchoolSAMLConfig }

func (r *samlCfgRepoStub) FindBySchoolID(context.Context, uint) (*models.SchoolSAMLConfig, error) {
	return r.saved, nil
}
func (r *samlCfgRepoStub) Save(_ context.Context, c *models.SchoolSAMLConfig) error {
	r.saved = c
	return nil
}
func (r *samlCfgRepoStub) ListEnabled(context.Context) ([]models.SchoolSAMLConfig, error) {
	if r.saved == nil || r.saved.Status != models.SAMLStatusEnabled {
		return nil, nil
	}
	return []models.SchoolSAMLConfig{*r.saved}, nil
}
func (r *samlCfgRepoStub) SaveWithDomainCheck(ctx context.Context, c *models.SchoolSAMLConfig, check func([]models.Organization) error) error {
	orgs, _ := loginOrgsStub{}.ListWithLoginSettings(ctx)
	if err := check(orgs); err != nil {
		return err
	}
	return r.Save(ctx, c)
}

// loginOrgsStub はロックの中で読む学園。学園 5 は ms.example.ac.jp を Microsoft に、学園 6 は SAML に振り分ける。
type loginOrgsStub struct{}

func (loginOrgsStub) ListWithLoginSettings(context.Context) ([]models.Organization, error) {
	return []models.Organization{
		{ID: 5, Status: models.OrgStatusActive, LoginMethod: models.OrgLoginMicrosoft, EmailDomains: "ms.example.ac.jp"},
		{ID: 6, Status: models.OrgStatusActive, LoginMethod: models.OrgLoginSAML, EmailDomains: "st.example.ac.jp"},
	}, nil
}

type samlSchoolRepoStub struct{ repository.SchoolRepository }

func (samlSchoolRepoStub) FindByID(id uint) (*models.School, error) {
	if id != 7 {
		return nil, nil
	}
	return &models.School{ID: 7, OrganizationID: 3, Name: "情報科学専門学校"}, nil
}

func newSAMLTestController(cfgs *samlCfgRepoStub) *SAMLController {
	svc := samlsso.NewService(cfgs, samlSchoolRepoStub{}, authsvc.NewOAuthCodeStore(nil), func() string { return "https://sp.test" })
	c := NewSAMLController(NewOAuthController(nil, nil, authsvc.NewOAuthCodeStore(nil)), svc, nil, nil)
	c.SetSchoolAccess(schoolAccessStub{})
	return c
}

// schoolAccessStub は管理者の担当校。restricted=false はシステム管理者（全校）。
type schoolAccessStub struct {
	restricted bool
	ids        []uint
}

func (s schoolAccessStub) ResolveAccess(bool, uint) (bool, []uint, error) {
	return s.restricted, s.ids, nil
}

// asAdmin は EchoAdminAuth が積む値（検証済みの管理者）を積む。
func asAdmin(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		ctx := context.WithValue(c.Request().Context(), middleware.AdminUserIDContextKey, uint(50))
		ctx = context.WithValue(ctx, middleware.AdminIsPlatformContextKey, true)
		c.SetRequest(c.Request().WithContext(ctx))
		return next(c)
	}
}

func TestSAMLLoginRedirectsWithReason(t *testing.T) {
	cases := []struct {
		name     string
		path     string
		cfg      *models.SchoolSAMLConfig
		wantCode string
	}{
		{"bind が無ければ始めない（コード交換でブラウザを確かめられない）", "/api/auth/saml/7/login", &models.SchoolSAMLConfig{SchoolID: 7, Status: models.SAMLStatusEnabled}, "auth_failed"},
		{"設定の無い学校は使えない", "/api/auth/saml/7/login?bind=b", nil, "saml_unavailable"},
		{"使わない状態の学校は使えない", "/api/auth/saml/7/login?bind=b", &models.SchoolSAMLConfig{SchoolID: 7, Status: models.SAMLStatusDisabled}, "saml_unavailable"},
		{"学校の ID が数字でなければ使えない", "/api/auth/saml/x/login?bind=b", nil, "saml_unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newSAMLTestController(&samlCfgRepoStub{saved: tc.cfg})
			e := echo.New()
			e.GET("/api/auth/saml/:school_id/login", c.Login)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("status = %d", rec.Code)
			}
			loc, _ := url.Parse(rec.Header().Get("Location"))
			if loc.Path != "/login" {
				t.Fatalf("ログイン画面へ戻していない: %s", loc)
			}
			if got := loc.Query().Get("error"); got != tc.wantCode {
				t.Fatalf("error = %q, want %q (Location %s)", got, tc.wantCode, loc)
			}
		})
	}
}

func TestSAMLPutConfigValidation(t *testing.T) {
	cases := []struct {
		name       string
		school     string
		body       string
		wantStatus int
	}{
		{"有効にするのにメタデータが無ければ 400", "7", `{"status":"enabled","allowed_email_domains":"example.ac.jp"}`, http.StatusBadRequest},
		{"知らない状態は 400", "7", `{"status":"on"}`, http.StatusBadRequest},
		{"いない学校は 404", "99", `{"status":"disabled"}`, http.StatusNotFound},
		{"使わない状態なら空でも保存できる", "7", `{"status":"disabled"}`, http.StatusOK},
		// 同じドメインは1つの方式にしか設定できない（SOCAIAGENT-985）
		{"Microsoft の学園のドメインは 409", "7", `{"status":"disabled","allowed_email_domains":"st.example.ac.jp, MS.example.ac.jp"}`, http.StatusConflict},
		{"SAML の学園のドメインとは重なってよい", "7", `{"status":"disabled","allowed_email_domains":"st.example.ac.jp"}`, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfgs := &samlCfgRepoStub{}
			c := newSAMLTestController(cfgs)
			e := echo.New()
			e.PUT("/api/admin/schools/:id/saml", c.PutConfig, asAdmin)
			req := httptest.NewRequest(http.MethodPut, "/api/admin/schools/"+tc.school+"/saml", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantStatus == http.StatusOK {
				if cfgs.saved == nil || cfgs.saved.StudentValues != "student" {
					t.Fatalf("保存されていない、または既定値が入っていない: %+v", cfgs.saved)
				}
				if !strings.Contains(rec.Body.String(), `"acs_url":"https://sp.test/api/auth/saml/7/acs"`) {
					t.Fatalf("SP の URL が返らない: %s", rec.Body.String())
				}
			} else if cfgs.saved != nil {
				t.Fatalf("誤った設定を保存した: %+v", cfgs.saved)
			}
		})
	}
}

// 設定はシステム管理者なら全校、学校の管理者なら担当校だけ。許すドメインはシステム管理者だけが変えられる。
func TestSAMLConfigSchoolAccess(t *testing.T) {
	platform := schoolAccessStub{}
	ownSchool := schoolAccessStub{restricted: true, ids: []uint{7}}
	otherSchool := schoolAccessStub{restricted: true, ids: []uint{8}}
	stored := &models.SchoolSAMLConfig{SchoolID: 7, Status: models.SAMLStatusDisabled, StudentValues: "student", AllowedEmailDomains: "st.example.ac.jp"}

	cases := []struct {
		name       string
		access     SchoolAccessResolver
		method     string
		body       string
		wantStatus int
		wantSaved  bool
	}{
		{"システム管理者はどの学校の設定も見られる", platform, http.MethodGet, "", http.StatusOK, false},
		{"学校の管理者は担当校の設定を見られる", ownSchool, http.MethodGet, "", http.StatusOK, false},
		{"学校の管理者は担当でない学校の設定を見られない", otherSchool, http.MethodGet, "", http.StatusForbidden, false},
		{"学校の管理者は担当でない学校の設定を保存できない", otherSchool, http.MethodPut, `{"status":"disabled","allowed_email_domains":"st.example.ac.jp"}`, http.StatusForbidden, false},
		{"学校の管理者はドメインを変えなければ担当校の設定を保存できる", ownSchool, http.MethodPut, `{"status":"disabled","idp_display_name":"学校のアカウント","allowed_email_domains":"st.example.ac.jp"}`, http.StatusOK, true},
		{"学校の管理者は許すドメインを変えられない", ownSchool, http.MethodPut, `{"status":"disabled","allowed_email_domains":"st.example.ac.jp,gmail.com"}`, http.StatusForbidden, false},
		{"システム管理者は許すドメインを変えられる", platform, http.MethodPut, `{"status":"disabled","allowed_email_domains":"st.example.ac.jp,example.ac.jp"}`, http.StatusOK, true},
		{"担当校を引けない設定ミスなら誰も触れない", nil, http.MethodGet, "", http.StatusInternalServerError, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := *stored
			cfgs := &samlCfgRepoStub{saved: &before}
			c := newSAMLTestController(cfgs)
			c.SetSchoolAccess(tc.access)
			e := echo.New()
			e.GET("/api/admin/schools/:id/saml", c.GetConfig, asAdmin)
			e.PUT("/api/admin/schools/:id/saml", c.PutConfig, asAdmin)
			req := httptest.NewRequest(tc.method, "/api/admin/schools/7/saml", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if saved := cfgs.saved != &before; saved != tc.wantSaved {
				t.Fatalf("saved = %v, want %v (%+v)", saved, tc.wantSaved, cfgs.saved)
			}
		})
	}
}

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
	return nil, nil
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
	return NewSAMLController(NewOAuthController(nil, nil, authsvc.NewOAuthCodeStore(nil)), svc, nil, nil)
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
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfgs := &samlCfgRepoStub{}
			c := newSAMLTestController(cfgs)
			e := echo.New()
			e.PUT("/api/admin/schools/:id/saml", c.PutConfig)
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

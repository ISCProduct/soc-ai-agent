package user

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Backend/domain/repository"
	"Backend/internal/middleware"
	"Backend/internal/models"
	"Backend/internal/services/companyportal"

	"github.com/labstack/echo/v4"
)

type fakeStudentScoutService struct {
	gotShare bool
	called   bool
	shareErr error
	// blocked・blockedErr は ListBlockedCompanies が返すもの（SOCAIAGENT-1019）
	blocked    []repository.BlockedCompany
	blockedErr error
}

func (f *fakeStudentScoutService) ListStudentScouts(uint, int, int) ([]companyportal.StudentScoutView, int64, error) {
	return nil, 0, nil
}
func (f *fakeStudentScoutService) MarkViewed(uint, uint) (*models.Scout, error) { return nil, nil }
func (f *fakeStudentScoutService) Accept(_ context.Context, _, id uint, share bool) (*models.Scout, error) {
	f.called = true
	f.gotShare = share
	s := &models.Scout{ID: id, Status: models.ScoutStatusAccepted}
	if share {
		at := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
		s.ContactSharedAt = &at
	}
	return s, nil
}
func (f *fakeStudentScoutService) Decline(uint, uint) (*models.Scout, error) { return nil, nil }
func (f *fakeStudentScoutService) BlockCompany(uint, uint) error             { return nil }
func (f *fakeStudentScoutService) ListBlockedCompanies(context.Context, uint) ([]repository.BlockedCompany, error) {
	if f.blockedErr != nil {
		return nil, f.blockedErr
	}
	return f.blocked, nil
}
func (f *fakeStudentScoutService) ContactShareEnabledFor(uint) (bool, error) {
	if f.shareErr != nil {
		return false, f.shareErr
	}
	return true, nil
}

// 同意欄を出すかの判定に失敗したら、一覧を成功（同意欄なし）で返さずエラーにする。
func TestStudentScoutController_List_同意可否の取得失敗はエラー(t *testing.T) {
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/api/user/scouts", nil)
	req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDContextKey, uint(10)))
	rec := httptest.NewRecorder()
	ctx := e.NewContext(req, rec)
	svc := &fakeStudentScoutService{shareErr: errors.New("db down")}
	if err := NewStudentScoutController(svc).List(ctx); err != nil {
		e.HTTPErrorHandler(err, ctx)
	}
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

// SOCAIAGENT-897: 承諾 API は share_email を受け取り、本文なし（従来の画面）は同意なしとして扱う。
func TestStudentScoutController_Accept_share_email(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		wantStatus int
		wantShare  bool
		wantShared bool
	}{
		{name: "本文なしは同意なし", body: "", wantStatus: http.StatusOK},
		{name: "share_email=false", body: `{"share_email":false}`, wantStatus: http.StatusOK},
		{name: "share_email=true", body: `{"share_email":true}`, wantStatus: http.StatusOK, wantShare: true, wantShared: true},
		{name: "壊れた本文は400で承諾しない", body: `{"share_email":`, wantStatus: http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := echo.New()
			req := httptest.NewRequest(http.MethodPost, "/api/user/scouts/1/accept", strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			}
			req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDContextKey, uint(10)))
			rec := httptest.NewRecorder()
			ctx := e.NewContext(req, rec)
			ctx.SetParamNames("id")
			ctx.SetParamValues("1")
			svc := &fakeStudentScoutService{}
			err := NewStudentScoutController(svc).Accept(ctx)
			if err != nil {
				e.HTTPErrorHandler(err, ctx)
			}
			if rec.Code != tc.wantStatus {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if tc.wantStatus != http.StatusOK {
				if svc.called {
					t.Fatal("不正な本文で承諾が走った")
				}
				return
			}
			if svc.gotShare != tc.wantShare {
				t.Fatalf("share=%v", svc.gotShare)
			}
			var got map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &got)
			if (got["contact_shared_at"] != nil) != tc.wantShared {
				t.Fatalf("contact_shared_at=%v", got["contact_shared_at"])
			}
		})
	}
}

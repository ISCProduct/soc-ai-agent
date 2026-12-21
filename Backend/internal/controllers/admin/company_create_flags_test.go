package admin_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/middleware"
	"Backend/internal/models"

	"github.com/stretchr/testify/mock"
)

// SOCAIAGENT-960: 企業の作成で、送った false はそのまま保存し、送らなかった is_active・is_provisional は true にする。
// 以前は GORM の default タグで、false を送っても true で保存されていた（「仮登録: いいえ」なのに is_provisional=1）。
func TestAdminCompanyController_Create_フラグ(t *testing.T) {
	tests := []struct {
		name            string
		body            string
		wantActive      bool
		wantProvisional bool
		wantVerified    bool
	}{
		{
			name:       "送らなければ有効・仮登録（URL が無いので認証済みにしない）",
			body:       `{"name":"テスト株式会社"}`,
			wantActive: true, wantProvisional: true,
		},
		{
			name:       "無効で作れる",
			body:       `{"name":"テスト株式会社","is_active":false}`,
			wantActive: false, wantProvisional: true,
		},
		{
			name:       "仮登録: いいえ（URL あり）は仮登録でなく、認証済み",
			body:       `{"name":"テスト株式会社","is_provisional":false,"source_url":"https://example.com"}`,
			wantActive: true, wantProvisional: false, wantVerified: true,
		},
		{
			name:       "仮登録: いいえでも URL が無ければ仮登録のまま（従来どおり）",
			body:       `{"name":"テスト株式会社","is_provisional":false}`,
			wantActive: true, wantProvisional: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mocks.CompanyRepositoryMock{}
			var created *models.Company
			repo.On("Create", mock.Anything).Run(func(args mock.Arguments) {
				created = args.Get(0).(*models.Company)
			}).Return(nil)
			audit := &mocks.AuditLogServiceMock{}
			audit.On("Record", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return()
			ctrl := admincontrollers.NewAdminCompanyController(repo, audit, nil)

			req := httptest.NewRequest(http.MethodPost, "/api/admin/companies", bytes.NewReader([]byte(tt.body)))
			req.Header.Set("Content-Type", "application/json")
			req = req.WithContext(context.WithValue(req.Context(), middleware.AdminUserIDContextKey, uint(7)))
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, ctrl.Create, testsupport.NewCtx(req, rec), http.StatusOK)

			if created == nil {
				t.Fatal("Create が呼ばれていない")
			}
			if created.IsActive != tt.wantActive || created.IsProvisional != tt.wantProvisional || created.IsVerified != tt.wantVerified {
				t.Fatalf("有効=%v 仮登録=%v 認証済み=%v, want %v %v %v",
					created.IsActive, created.IsProvisional, created.IsVerified, tt.wantActive, tt.wantProvisional, tt.wantVerified)
			}
		})
	}
}

func TestAdminCompanyController_Create_不正な本文は400(t *testing.T) {
	for name, body := range map[string]string{"JSON でない": `{`, "名前が無い": `{"is_active":false}`} {
		t.Run(name, func(t *testing.T) {
			repo := &mocks.CompanyRepositoryMock{}
			ctrl := admincontrollers.NewAdminCompanyController(repo, &mocks.AuditLogServiceMock{}, nil)
			req := httptest.NewRequest(http.MethodPost, "/api/admin/companies", bytes.NewReader([]byte(body)))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, ctrl.Create, testsupport.NewCtx(req, rec), http.StatusBadRequest)
			repo.AssertNotCalled(t, "Create", mock.Anything)
		})
	}
}

package admin_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/mock"

	"Backend/domain/repository"
	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/services/school"
)

// SOCAIAGENT-1051: 担当校に限られる管理者の編集は、担当校かを確かめたときの所属を保存の条件に渡す。
// 保存までに所属が変わっていたら（リポジトリが ErrUserScopeChanged）、保存せず 409 で取り直しを促す。

func scopeUpdateCtx(adminID uint) echo.Context {
	body, _ := json.Marshal(map[string]any{"name": "新しい名前"})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPut, "/api/admin/users/20", bytes.NewReader(body)), adminID)
	req.Header.Set("Content-Type", "application/json")
	ctx := testsupport.NewCtx(req, httptest.NewRecorder())
	ctx.SetParamNames("id")
	ctx.SetParamValues("20")
	return ctx
}

// restrictedScopeController は、担当校 5（学園 3）の管理者 1 と、学校 5 の利用者 20 を用意する。
func restrictedScopeController(userRepo *mocks.UserRepositoryMock, audit *mocks.AuditLogServiceMock) *admincontrollers.AdminUserController {
	schoolID := uint(5)
	userRepo.On("GetUserByID", uint(20)).Return(&models.User{ID: 20, OrganizationID: 3, SchoolID: &schoolID}, nil)
	schoolRepo := &mocks.SchoolRepositoryMock{}
	schoolRepo.On("ListSchoolsForAdmin", uint(1)).Return([]models.School{{ID: 5, OrganizationID: 3}}, nil)
	schoolRepo.On("FindByID", schoolID).Return(&models.School{ID: 5, OrganizationID: 3}, nil)
	ctrl := admincontrollers.NewAdminUserController(userRepo, audit)
	ctrl.SetSchoolService(school.NewSchoolService(schoolRepo, nil))
	return ctrl
}

func scopeIs(org uint, schoolID uint) any {
	return mock.MatchedBy(func(c repository.AdminUserChanges) bool {
		return c.Scope != nil && c.Scope.OrganizationID == org && c.Scope.SchoolID != nil && *c.Scope.SchoolID == schoolID &&
			c.Name != nil && *c.Name == "新しい名前"
	})
}

func TestAdminUserController_Update_担当校の管理者は確かめた所属を条件に渡す(t *testing.T) {
	userRepo := &mocks.UserRepositoryMock{}
	audit := &mocks.AuditLogServiceMock{}
	ctrl := restrictedScopeController(userRepo, audit)
	userRepo.On("AdminUpdateUser", mock.Anything, uint(20), scopeIs(3, 5)).Return(true, nil)
	audit.On("Record", mock.Anything, "user.update", "user", uint(20), mock.Anything).Return()

	testsupport.AssertStatus(t, ctrl.Update, scopeUpdateCtx(1), http.StatusOK)
	userRepo.AssertExpectations(t)
	audit.AssertExpectations(t)
}

func TestAdminUserController_Update_所属が変わっていたら409で保存しない(t *testing.T) {
	userRepo := &mocks.UserRepositoryMock{}
	audit := &mocks.AuditLogServiceMock{}
	ctrl := restrictedScopeController(userRepo, audit)
	userRepo.On("AdminUpdateUser", mock.Anything, uint(20), scopeIs(3, 5)).Return(false, repository.ErrUserScopeChanged)

	err := ctrl.Update(scopeUpdateCtx(1))
	var he *echo.HTTPError
	if !errors.As(err, &he) || he.Code != http.StatusConflict {
		t.Fatalf("err=%v", err)
	}
	if msg, _ := he.Message.(string); !strings.Contains(msg, "所属が変わった") {
		t.Errorf("message=%v", he.Message)
	}
	userRepo.AssertExpectations(t)
	// 保存していないので監査ログにも残さない
	audit.AssertNotCalled(t, "Record", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func TestAdminUserController_Update_制限の無い管理者は所属を条件にしない(t *testing.T) {
	userRepo := &mocks.UserRepositoryMock{}
	audit := &mocks.AuditLogServiceMock{}
	schoolID := uint(5)
	userRepo.On("GetUserByID", uint(20)).Return(&models.User{ID: 20, OrganizationID: 3, SchoolID: &schoolID}, nil)
	userRepo.On("AdminUpdateUser", mock.Anything, uint(20), mock.MatchedBy(func(c repository.AdminUserChanges) bool {
		return c.Scope == nil && c.Name != nil && *c.Name == "新しい名前"
	})).Return(true, nil)
	audit.On("Record", mock.Anything, "user.update", "user", uint(20), mock.Anything).Return()
	ctrl := admincontrollers.NewAdminUserController(userRepo, audit)
	ctrl.SetSchoolService(testsupport.NewUnrestrictedSchoolService(42))

	testsupport.AssertStatus(t, ctrl.Update, scopeUpdateCtx(42), http.StatusOK)
	userRepo.AssertExpectations(t)
}

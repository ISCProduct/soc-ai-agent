package admin_test

// Admin系軽量コントローラーのHTTPハンドラーテスト (Issue #429)
//
// 対象: AdminAuditController, AdminScraperSessionController,
//       AdminScoreValidationController, AdminProfileRecalculationController,
//       AdminUserController
//
// 実行: cd Backend && go test ./internal/controllers/admin/... -run "AdminAudit|AdminScraper|AdminScore|AdminProfile|AdminUser" -v

import (
	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/services/admin"
	"Backend/internal/services/flywheel"
	"Backend/internal/services/school"
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/mock"
)

// ===== AdminAuditController =====

func TestAdminAuditController_List_ServiceError(t *testing.T) {
	svc := &mocks.AuditLogServiceMock{}
	svc.On("List", 50).Return(nil, errors.New("db error"))

	req := httptest.NewRequest(http.MethodGet, "/api/admin/audit-logs", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminAuditController(svc).List, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	svc.AssertExpectations(t)
}

func TestAdminAuditController_List_Success(t *testing.T) {
	svc := &mocks.AuditLogServiceMock{}
	logs := []models.AuditLog{{ActorEmail: "admin@example.com", Action: "user.update"}}
	svc.On("List", 50).Return(logs, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/audit-logs", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminAuditController(svc).List, testsupport.NewCtx(req, rec), http.StatusOK)
	svc.AssertExpectations(t)
}

func TestAdminAuditController_List_CustomLimit(t *testing.T) {
	svc := &mocks.AuditLogServiceMock{}
	svc.On("List", 10).Return([]models.AuditLog{}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/audit-logs?limit=10", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminAuditController(svc).List, testsupport.NewCtx(req, rec), http.StatusOK)
	svc.AssertExpectations(t)
}

// ===== AdminScraperSessionController =====

func TestAdminScraperSessionController_Sessions_List_ServiceError(t *testing.T) {
	svc := &mocks.ScraperSessionServiceMock{}
	svc.On("List").Return(nil, errors.New("db error"))

	req := httptest.NewRequest(http.MethodGet, "/api/admin/scraper-sessions", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminScraperSessionController(svc).List, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	svc.AssertExpectations(t)
}

func TestAdminScraperSessionController_Sessions_List_Success(t *testing.T) {
	svc := &mocks.ScraperSessionServiceMock{}
	svc.On("List").Return([]models.ScraperSession{{SiteKey: "mynavi"}}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/scraper-sessions", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminScraperSessionController(svc).List, testsupport.NewCtx(req, rec), http.StatusOK)
	svc.AssertExpectations(t)
}

func TestAdminScraperSessionController_Sessions_Upsert_InvalidBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/admin/scraper-sessions", bytes.NewBufferString("not-json"))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminScraperSessionController(nil).Upsert, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestAdminScraperSessionController_Sessions_Upsert_InvalidExpiresAt(t *testing.T) {
	expiresAt := "not-a-date"
	body, _ := json.Marshal(map[string]interface{}{
		"site_key":   "mynavi",
		"cookies":    "session=abc",
		"expires_at": expiresAt,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/admin/scraper-sessions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminScraperSessionController(nil).Upsert, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestAdminScraperSessionController_Sessions_Upsert_Success(t *testing.T) {
	svc := &mocks.ScraperSessionServiceMock{}
	session := &models.ScraperSession{SiteKey: "mynavi"}
	svc.On("Upsert", mock.Anything).Return(session, nil)

	body, _ := json.Marshal(map[string]string{
		"site_key": "mynavi",
		"cookies":  "session=abc",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/admin/scraper-sessions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminScraperSessionController(svc).Upsert, testsupport.NewCtx(req, rec), http.StatusOK)
	svc.AssertExpectations(t)
}

func TestAdminScraperSessionController_SessionDetail_MissingSiteKey(t *testing.T) {
	req := httptest.NewRequest(http.MethodDelete, "/api/admin/scraper-sessions/", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("site_key")
	ctx.SetParamValues("")
	testsupport.AssertStatus(t, admincontrollers.NewAdminScraperSessionController(nil).Delete, ctx, http.StatusBadRequest)
}

func TestAdminScraperSessionController_SessionDetail_ServiceError(t *testing.T) {
	svc := &mocks.ScraperSessionServiceMock{}
	svc.On("Delete", "mynavi").Return(errors.New("not found"))

	req := httptest.NewRequest(http.MethodDelete, "/api/admin/scraper-sessions/mynavi", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("site_key")
	ctx.SetParamValues("mynavi")
	testsupport.AssertStatus(t, admincontrollers.NewAdminScraperSessionController(svc).Delete, ctx, http.StatusInternalServerError)
	svc.AssertExpectations(t)
}

func TestAdminScraperSessionController_SessionDetail_Success(t *testing.T) {
	svc := &mocks.ScraperSessionServiceMock{}
	svc.On("Delete", "mynavi").Return(nil)

	req := httptest.NewRequest(http.MethodDelete, "/api/admin/scraper-sessions/mynavi", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("site_key")
	ctx.SetParamValues("mynavi")
	testsupport.AssertStatus(t, admincontrollers.NewAdminScraperSessionController(svc).Delete, ctx, http.StatusNoContent)
	svc.AssertExpectations(t)
}

// ===== AdminScoreValidationController =====

func TestAdminScoreValidationController_GetCorrelation_Success(t *testing.T) {
	svc := &mocks.ScoreValidationServiceMock{}
	svc.On("GetCorrelationReport").Return(&admin.CorrelationReport{}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/score-validation/correlation", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminScoreValidationController(svc).GetCorrelation, testsupport.NewCtx(req, rec), http.StatusOK)
	svc.AssertExpectations(t)
}

func TestAdminScoreValidationController_GetCorrelation_Error(t *testing.T) {
	svc := &mocks.ScoreValidationServiceMock{}
	svc.On("GetCorrelationReport").Return(nil, errors.New("db error"))

	req := httptest.NewRequest(http.MethodGet, "/api/admin/score-validation/correlation", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminScoreValidationController(svc).GetCorrelation, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	svc.AssertExpectations(t)
}

func TestAdminScoreValidationController_GetCalibration_Success(t *testing.T) {
	svc := &mocks.ScoreValidationServiceMock{}
	svc.On("GetCurrentCalibration").Return([]models.ScoreCalibrationWeight{}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/score-validation/calibration", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminScoreValidationController(svc).GetCalibration, testsupport.NewCtx(req, rec), http.StatusOK)
	svc.AssertExpectations(t)
}

func TestAdminScoreValidationController_RunCalibration_Success(t *testing.T) {
	svc := &mocks.ScoreValidationServiceMock{}
	svc.On("RunCalibration").Return(&admin.CalibrationResult{}, nil)

	req := httptest.NewRequest(http.MethodPost, "/api/admin/score-validation/calibration/run", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminScoreValidationController(svc).RunCalibration, testsupport.NewCtx(req, rec), http.StatusCreated)
	svc.AssertExpectations(t)
}

func TestAdminScoreValidationController_ListVariants_Success(t *testing.T) {
	svc := &mocks.ScoreValidationServiceMock{}
	svc.On("ListAllVariants").Return([]models.QuestionVariant{
		{ExperimentName: "exp-a", VariantName: "control"},
		{ExperimentName: "exp-b", VariantName: "treatment"},
	}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/score-validation/variants", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminScoreValidationController(svc).ListVariants, testsupport.NewCtx(req, rec), http.StatusOK)
	svc.AssertExpectations(t)
}

func TestAdminScoreValidationController_CreateVariant_Success(t *testing.T) {
	svc := &mocks.ScoreValidationServiceMock{}
	variant := &models.QuestionVariant{ExperimentName: "exp-a", VariantName: "control"}
	svc.On("CreateVariant", "exp-a", "control", "", 0.5).Return(variant, nil)

	body, _ := json.Marshal(map[string]string{
		"experiment_name": "exp-a",
		"variant_name":    "control",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/admin/score-validation/variants", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminScoreValidationController(svc).CreateVariant, testsupport.NewCtx(req, rec), http.StatusCreated)
	svc.AssertExpectations(t)
}

func TestAdminScoreValidationController_GetVariantResults_MissingExperiment(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/admin/score-validation/variants/results", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminScoreValidationController(nil).GetVariantResults, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

// ===== AdminProfileRecalculationController =====

func TestAdminProfileRecalculationController_RecalculateOne_InvalidCompanyID(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/admin/profile-recalculation/abc", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("company_id")
	ctx.SetParamValues("abc")
	testsupport.AssertStatus(t, admincontrollers.NewAdminProfileRecalculationController(nil).RecalculateOne, ctx, http.StatusBadRequest)
}

func TestAdminProfileRecalculationController_RecalculateAll_Success(t *testing.T) {
	svc := &mocks.ProfileRecalculationServiceMock{}
	svc.On("RecalculateAll", 0).Return([]*flywheel.RecalculationResult{}, nil)

	req := httptest.NewRequest(http.MethodPost, "/api/admin/profile-recalculation", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminProfileRecalculationController(svc).RecalculateAll, testsupport.NewCtx(req, rec), http.StatusOK)
	svc.AssertExpectations(t)
}

func TestAdminProfileRecalculationController_RecalculateOne_Success(t *testing.T) {
	svc := &mocks.ProfileRecalculationServiceMock{}
	svc.On("RecalculateCompany", uint(1), 0).Return(&flywheel.RecalculationResult{CompanyID: 1}, nil)

	req := httptest.NewRequest(http.MethodPost, "/api/admin/profile-recalculation/1", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("company_id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, admincontrollers.NewAdminProfileRecalculationController(svc).RecalculateOne, ctx, http.StatusOK)
	svc.AssertExpectations(t)
}

func TestAdminProfileRecalculationController_Rollback_Success(t *testing.T) {
	svc := &mocks.ProfileRecalculationServiceMock{}
	svc.On("Rollback", uint(1)).Return(nil)

	req := httptest.NewRequest(http.MethodPost, "/api/admin/profile-recalculation/1/rollback", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("company_id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, admincontrollers.NewAdminProfileRecalculationController(svc).Rollback, ctx, http.StatusOK)
	svc.AssertExpectations(t)
}

func TestAdminProfileRecalculationController_GetHistory_Success(t *testing.T) {
	svc := &mocks.ProfileRecalculationServiceMock{}
	svc.On("GetHistory", uint(1)).Return([]*models.CompanyProfileUpdateHistory{}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/profile-recalculation/1/history", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("company_id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, admincontrollers.NewAdminProfileRecalculationController(svc).GetHistory, ctx, http.StatusOK)
	svc.AssertExpectations(t)
}

// ===== AdminUserController =====

func TestAdminUserController_List_ServiceError(t *testing.T) {
	repo := &mocks.UserRepositoryMock{}
	repo.On("ListUsersPaged", 25, 0, "", mock.Anything).Return(nil, int64(0), errors.New("db error"))

	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/users", nil), nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminUserController(repo, nil).List, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	repo.AssertExpectations(t)
}

func TestAdminUserController_List_Success(t *testing.T) {
	repo := &mocks.UserRepositoryMock{}
	users := []models.User{{Email: "user@example.com"}}
	repo.On("ListUsersPaged", 25, 0, "", mock.Anything).Return(users, int64(1), nil)

	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/users", nil), nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminUserController(repo, nil).List, testsupport.NewCtx(req, rec), http.StatusOK)
	repo.AssertExpectations(t)
}

func TestAdminUserController_Update_InvalidUserID(t *testing.T) {
	req := httptest.NewRequest(http.MethodPut, "/api/admin/users/abc", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("abc")
	testsupport.AssertStatus(t, admincontrollers.NewAdminUserController(nil, nil).Update, ctx, http.StatusBadRequest)
}

func TestAdminUserController_Update_InvalidBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPut, "/api/admin/users/1", bytes.NewBufferString("not-json"))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, admincontrollers.NewAdminUserController(nil, nil).Update, ctx, http.StatusBadRequest)
}

func TestAdminUserController_Update_UserNotFound(t *testing.T) {
	repo := &mocks.UserRepositoryMock{}
	repo.On("GetUserByID", uint(1)).Return(nil, nil) // 本物の GetUserByID は、見つからないとき (nil, nil) を返す（SOCAIAGENT-776）

	body, _ := json.Marshal(map[string]bool{"is_admin": true})
	req := httptest.NewRequest(http.MethodPut, "/api/admin/users/1", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, admincontrollers.NewAdminUserController(repo, nil).Update, ctx, http.StatusNotFound)
	repo.AssertExpectations(t)
}

func TestAdminUserController_Update_InvalidTargetLevel(t *testing.T) {
	repo := &mocks.UserRepositoryMock{}
	user := &models.User{Email: "user@example.com"}
	repo.On("GetUserByID", uint(1)).Return(user, nil)

	targetLevel := "invalid"
	body, _ := json.Marshal(map[string]*string{"target_level": &targetLevel})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPut, "/api/admin/users/1", bytes.NewReader(body)), 42)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	ctrl := admincontrollers.NewAdminUserController(repo, nil)
	ctrl.SetSchoolService(testsupport.NewUnrestrictedSchoolService(42))
	testsupport.AssertStatus(t, ctrl.Update, ctx, http.StatusBadRequest)
	repo.AssertExpectations(t)
}

func TestAdminUserController_Update_Success(t *testing.T) {
	repo := &mocks.UserRepositoryMock{}
	audit := &mocks.AuditLogServiceMock{}
	user := &models.User{Email: "user@example.com"}
	repo.On("GetUserByID", uint(1)).Return(user, nil)
	repo.On("AdminUpdateUser", mock.Anything, mock.Anything, mock.Anything).Return(true, nil)
	audit.On("Record", "", "user.update", "user", uint(0), mock.Anything).Return()

	isAdmin := true
	body, _ := json.Marshal(map[string]*bool{"is_admin": &isAdmin})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPut, "/api/admin/users/1", bytes.NewReader(body)), 42)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	ctrl := admincontrollers.NewAdminUserController(repo, audit)
	ctrl.SetSchoolService(testsupport.NewUnrestrictedSchoolService(42))
	testsupport.AssertStatus(t, ctrl.Update, ctx, http.StatusOK)
	repo.AssertExpectations(t)
	audit.AssertExpectations(t)
}

// #980: school scope制限のあるadminは、担当校外のユーザーを更新できない(403)。
func TestAdminUserController_Update_SchoolAccessDenied(t *testing.T) {
	repo := &mocks.UserRepositoryMock{}
	otherSchoolID := uint(99)
	user := &models.User{Email: "user@example.com", SchoolID: &otherSchoolID}
	repo.On("GetUserByID", uint(1)).Return(user, nil)

	schoolRepo := &mocks.SchoolRepositoryMock{}
	schoolRepo.On("ListSchoolsForAdmin", uint(42)).Return([]models.School{{ID: 1}}, nil)
	// 対象ユーザーの学園と一致する学校を返す（#1675 の学園一致検査を通す）。
	// 403 の理由は「担当校(1)に含まれない学校(99)だから」であり、学園不一致ではない。
	schoolRepo.On("FindByID", otherSchoolID).Return(&models.School{ID: otherSchoolID}, nil)

	isAdmin := true
	body, _ := json.Marshal(map[string]*bool{"is_admin": &isAdmin})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPut, "/api/admin/users/1", bytes.NewReader(body)), 42)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	ctrl := admincontrollers.NewAdminUserController(repo, nil)
	ctrl.SetSchoolService(school.NewSchoolService(schoolRepo, nil))
	testsupport.AssertStatus(t, ctrl.Update, ctx, http.StatusForbidden)
	repo.AssertExpectations(t)
}

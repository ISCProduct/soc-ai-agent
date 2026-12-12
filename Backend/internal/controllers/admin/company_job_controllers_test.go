package admin_test

// AdminCompany・AdminJobコントローラーのHTTPハンドラーテスト (Issue #430)
//
// 実行: cd Backend && go test ./internal/controllers/admin/... -run "AdminCompany|AdminJob" -v

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/controllers/httpapi"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"

	"github.com/stretchr/testify/mock"
	"gorm.io/gorm"
)

// ===== AdminCompanyController =====

func newAdminCompanyController(repo *mocks.CompanyRepositoryMock, audit *mocks.AuditLogServiceMock) *admincontrollers.AdminCompanyController {
	return admincontrollers.NewAdminCompanyController(repo, audit, nil)
}

func TestAdminCompanyController_List_ServiceError(t *testing.T) {
	repo := &mocks.CompanyRepositoryMock{}
	repo.On("ListActiveFiltered", 50, 0, "", "", "", "", "", mock.Anything).Return(nil, int64(0), errors.New("db error"))

	req := httptest.NewRequest(http.MethodGet, "/api/admin/companies", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCompanyController(repo, nil).List, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
}

func TestAdminCompanyController_List_Success(t *testing.T) {
	repo := &mocks.CompanyRepositoryMock{}
	repo.On("ListActiveFiltered", 50, 0, "", "", "", "", "", mock.Anything).Return([]models.Company{{Name: "Test Corp"}}, int64(1), nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/companies", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCompanyController(repo, nil).List, testsupport.NewCtx(req, rec), http.StatusOK)
	repo.AssertExpectations(t)
}

func TestAdminCompanyController_Create_InvalidBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/admin/companies", bytes.NewBufferString("not-json"))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminCompanyController(nil, nil, nil).Create, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestAdminCompanyController_Create_MissingName(t *testing.T) {
	body, _ := json.Marshal(map[string]string{"prefecture": "東京都"})
	req := httptest.NewRequest(http.MethodPost, "/api/admin/companies", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminCompanyController(nil, nil, nil).Create, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestAdminCompanyController_Create_Success(t *testing.T) {
	repo := &mocks.CompanyRepositoryMock{}
	audit := &mocks.AuditLogServiceMock{}
	repo.On("Create", mock.Anything).Return(nil)
	audit.On("Record", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return()

	body, _ := json.Marshal(map[string]string{"name": "Test Corp"})
	req := httptest.NewRequest(http.MethodPost, "/api/admin/companies", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCompanyController(repo, audit).Create, testsupport.NewCtx(req, rec), http.StatusOK)
	repo.AssertExpectations(t)
}

func TestAdminCompanyController_Get_InvalidID(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/admin/companies/abc", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("abc")
	testsupport.AssertStatus(t, admincontrollers.NewAdminCompanyController(nil, nil, nil).Get, ctx, http.StatusBadRequest)
}

func TestAdminCompanyController_Get_NotFound(t *testing.T) {
	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(nil, gorm.ErrRecordNotFound) // 本物のリポジトリは gorm のエラーを返す（SOCAIAGENT-776）

	req := httptest.NewRequest(http.MethodGet, "/api/admin/companies/1", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newAdminCompanyController(repo, nil).Get, ctx, http.StatusNotFound)
	repo.AssertExpectations(t)
}

func TestAdminCompanyController_Get_Success(t *testing.T) {
	repo := &mocks.CompanyRepositoryMock{}
	company := &models.Company{Name: "Test Corp"}
	repo.On("FindByID", uint(1)).Return(company, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/companies/1", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newAdminCompanyController(repo, nil).Get, ctx, http.StatusOK)
	repo.AssertExpectations(t)
}

func TestAdminCompanyController_Update_Success(t *testing.T) {
	repo := &mocks.CompanyRepositoryMock{}
	audit := &mocks.AuditLogServiceMock{}
	company := &models.Company{Name: "Test Corp"}
	repo.On("FindByID", uint(1)).Return(company, nil)
	repo.On("Update", mock.Anything).Return(nil)
	audit.On("Record", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return()

	body, _ := json.Marshal(map[string]string{"name": "Updated Corp"})
	req := httptest.NewRequest(http.MethodPut, "/api/admin/companies/1", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newAdminCompanyController(repo, audit).Update, ctx, http.StatusOK)
	repo.AssertExpectations(t)
}

func TestAdminCompanyController_Publish_Success(t *testing.T) {
	repo := &mocks.CompanyRepositoryMock{}
	audit := &mocks.AuditLogServiceMock{}
	company := &models.Company{Name: "Test Corp"}
	cid := uint(1)
	repo.On("FindByID", uint(1)).Return(company, nil)
	repo.On("GetWeightProfile", uint(1), (*uint)(nil)).Return(&models.CompanyWeightProfile{CompanyID: 1}, nil)
	repo.On("Update", mock.Anything).Return(nil)
	repo.On("ListJobPositions", &cid, (*uint)(nil), 1000).Return([]models.CompanyJobPosition{
		{ID: 9, CompanyID: 1, DataStatus: "draft"},
	}, nil)
	repo.On("UpdateJobPosition", mock.MatchedBy(func(p *models.CompanyJobPosition) bool {
		return p.ID == 9 && p.DataStatus == "published"
	})).Return(nil)
	audit.On("Record", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return()

	req := httptest.NewRequest(http.MethodPatch, "/api/admin/companies/1/publish", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newAdminCompanyController(repo, audit).Publish, ctx, http.StatusOK)
	repo.AssertExpectations(t)
	if !company.IsVerified {
		t.Fatal("公開しても is_verified が false のままだと、企業ポータルの学生検索は403のまま")
	}
}

func TestAdminCompanyController_Publish_RequiresWeightProfile(t *testing.T) {
	repo := &mocks.CompanyRepositoryMock{}
	company := &models.Company{Name: "Test Corp"}
	repo.On("FindByID", uint(1)).Return(company, nil)
	repo.On("GetWeightProfile", uint(1), (*uint)(nil)).Return(nil, gorm.ErrRecordNotFound)

	req := httptest.NewRequest(http.MethodPatch, "/api/admin/companies/1/publish", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newAdminCompanyController(repo, nil).Publish, ctx, http.StatusBadRequest)
	repo.AssertExpectations(t)
}

func TestAdminCompanyController_Verify_審査を完了できる(t *testing.T) {
	repo := &mocks.CompanyRepositoryMock{}
	audit := &mocks.AuditLogServiceMock{}
	company := &models.Company{Name: "自己登録株式会社", IsVerified: false}
	repo.On("FindByID", uint(1)).Return(company, nil)
	repo.On("Update", mock.MatchedBy(func(c *models.Company) bool {
		return c.IsVerified && c.DataStatus != "published"
	})).Return(nil)
	audit.On("Record", mock.Anything, "company.verify", "company", mock.Anything, mock.Anything).Return()

	body, _ := json.Marshal(map[string]bool{"verified": true})
	req := httptest.NewRequest(http.MethodPatch, "/api/admin/companies/1/verify", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newAdminCompanyController(repo, audit).Verify, ctx, http.StatusOK)
	repo.AssertExpectations(t)
}

func TestAdminCompanyController_Verify_フラグ未指定は400(t *testing.T) {
	body, _ := json.Marshal(map[string]string{"name": "無視される"})
	req := httptest.NewRequest(http.MethodPatch, "/api/admin/companies/1/verify", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, admincontrollers.NewAdminCompanyController(nil, nil, nil).Verify, ctx, http.StatusBadRequest)
}

func TestAdminCompanyController_Publish_NotFound(t *testing.T) {
	repo := &mocks.CompanyRepositoryMock{}
	repo.On("FindByID", uint(1)).Return(nil, gorm.ErrRecordNotFound)

	req := httptest.NewRequest(http.MethodPatch, "/api/admin/companies/1/publish", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newAdminCompanyController(repo, nil).Publish, ctx, http.StatusNotFound)
	repo.AssertExpectations(t)
}

func TestAdminCompanyController_Reject_Success(t *testing.T) {
	repo := &mocks.CompanyRepositoryMock{}
	audit := &mocks.AuditLogServiceMock{}
	company := &models.Company{Name: "Test Corp"}
	repo.On("FindByID", uint(1)).Return(company, nil)
	repo.On("Update", mock.Anything).Return(nil)
	audit.On("Record", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return()

	req := httptest.NewRequest(http.MethodPatch, "/api/admin/companies/1/reject", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newAdminCompanyController(repo, audit).Reject, ctx, http.StatusOK)
	repo.AssertExpectations(t)
}

// ===== AdminJobController =====

func newAdminJobController(companyRepo *mocks.CompanyRepositoryMock, jobCatRepo *mocks.JobCategoryRepositoryMock, gradRepo *mocks.GraduateEmploymentRepositoryMock, audit *mocks.AuditLogServiceMock) *admincontrollers.AdminJobController {
	return admincontrollers.NewAdminJobController(companyRepo, jobCatRepo, gradRepo, audit)
}

func TestAdminJobController_JobCategories_ServiceError(t *testing.T) {
	jobCatRepo := &mocks.JobCategoryRepositoryMock{}
	jobCatRepo.On("FindAll", mock.Anything).Return(nil, errors.New("db error"))

	req := httptest.NewRequest(http.MethodGet, "/api/admin/job-categories", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminJobController(nil, jobCatRepo, nil, nil).JobCategories, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	jobCatRepo.AssertExpectations(t)
}

func TestAdminJobController_JobCategories_Success(t *testing.T) {
	jobCatRepo := &mocks.JobCategoryRepositoryMock{}
	categories := []models.JobCategory{{Name: "Engineer"}}
	jobCatRepo.On("FindAll", mock.Anything).Return(categories, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/job-categories", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminJobController(nil, jobCatRepo, nil, nil).JobCategories, testsupport.NewCtx(req, rec), http.StatusOK)
	jobCatRepo.AssertExpectations(t)
}

func TestAdminJobController_JobPositions_List_Success(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	positions := []models.CompanyJobPosition{{Title: "Software Engineer"}}
	companyRepo.On("ListJobPositionsPage", mock.Anything, (*uint)(nil), (*uint)(nil), 51, 0).Return(positions, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/job-positions", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminJobController(companyRepo, nil, nil, nil).JobPositions, testsupport.NewCtx(req, rec), http.StatusOK)
	companyRepo.AssertExpectations(t)
}

func TestAdminJobController_GraduateEmployments_List_Success(t *testing.T) {
	gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
	entries := []models.GraduateEmployment{{GraduateName: "Test User"}}
	gradRepo.On("List", (*uint)(nil), (*uint)(nil), 50).Return(entries, nil)

	// schoolScope 適用ルートなので、絞り込み対象(ここでは絞り込みなし)を context に載せる
	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/graduate-employments", nil), nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminJobController(nil, nil, gradRepo, nil).GraduateEmployments, testsupport.NewCtx(req, rec), http.StatusOK)
	gradRepo.AssertExpectations(t)
}

// TestAdminJobController_ListLimitClamped は求人・卒業生一覧の limit が上限で頭打ちになることを検証する（SOCAIAGENT-739）。
func TestAdminJobController_ListLimitClamped(t *testing.T) {
	tests := []struct {
		name      string
		query     string
		wantLimit int
	}{
		{name: "未指定は50件", query: "", wantLimit: 50},
		{name: "巨大な limit は上限", query: "?limit=1000000", wantLimit: httpapi.MaxListLimit},
		{name: "上限内はそのまま", query: "?limit=20", wantLimit: 20},
	}
	for _, tt := range tests {
		t.Run("求人/"+tt.name, func(t *testing.T) {
			companyRepo := &mocks.CompanyRepositoryMock{}
			companyRepo.On("ListJobPositionsPage", mock.Anything, (*uint)(nil), (*uint)(nil), tt.wantLimit+1, 0).Return([]models.CompanyJobPosition{}, nil)
			req := httptest.NewRequest(http.MethodGet, "/api/admin/job-positions"+tt.query, nil)
			testsupport.AssertStatus(t, newAdminJobController(companyRepo, nil, nil, nil).JobPositions, testsupport.NewCtx(req, httptest.NewRecorder()), http.StatusOK)
			companyRepo.AssertExpectations(t)
		})
		t.Run("卒業生/"+tt.name, func(t *testing.T) {
			gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
			gradRepo.On("List", (*uint)(nil), (*uint)(nil), tt.wantLimit).Return([]models.GraduateEmployment{}, nil)
			req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/graduate-employments"+tt.query, nil), nil)
			testsupport.AssertStatus(t, newAdminJobController(nil, nil, gradRepo, nil).GraduateEmployments, testsupport.NewCtx(req, httptest.NewRecorder()), http.StatusOK)
			gradRepo.AssertExpectations(t)
		})
	}
}

func TestAdminJobController_JobPositions_OffsetAndHasMore(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	rows := make([]models.CompanyJobPosition, httpapi.MaxListLimit+1)
	companyRepo.On("ListJobPositionsPage", mock.Anything, (*uint)(nil), (*uint)(nil), httpapi.MaxListLimit+1, 100).Return(rows, nil)

	// limit=200 は 100 に頭打ちされる。続きは offset で取り、1件多い取得で has_more を返す。
	req := httptest.NewRequest(http.MethodGet, "/api/admin/job-positions?limit=200&offset=100", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminJobController(companyRepo, nil, nil, nil).JobPositions, testsupport.NewCtx(req, rec), http.StatusOK)

	var body struct {
		Positions []models.CompanyJobPosition `json:"positions"`
		HasMore   bool                        `json:"has_more"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.HasMore || len(body.Positions) != httpapi.MaxListLimit {
		t.Fatalf("has_more=%v len=%d", body.HasMore, len(body.Positions))
	}
	companyRepo.AssertExpectations(t)
}

func TestAdminJobController_JobPositions_OffsetTooLarge(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	req := httptest.NewRequest(http.MethodGet, "/api/admin/job-positions?offset=1000001", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminJobController(companyRepo, nil, nil, nil).JobPositions, testsupport.NewCtx(req, rec), http.StatusBadRequest)
	companyRepo.AssertNotCalled(t, "ListJobPositionsPage")
}

func TestAdminJobController_GraduateEmploymentSummary_NoNames(t *testing.T) {
	gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
	gradRepo.On("PlacementFacts", mock.Anything, (*uint)(nil)).Return([]models.GraduatePlacement{
		{GraduationYear: 2024, SchoolName: "A校", Industry: "IT"},
		{GraduationYear: 2024, SchoolName: "A校", Industry: "IT"},
	}, nil)
	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/graduate-employments/summary", nil), nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminJobController(nil, nil, gradRepo, nil).GraduateEmploymentSummary, testsupport.NewCtx(req, rec), http.StatusOK)
	gradRepo.AssertExpectations(t)
	if strings.Contains(rec.Body.String(), "graduate_name") || !strings.Contains(rec.Body.String(), `"offer_rate_available":false`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestAdminJobController_GetGraduateEmployment_InvalidID(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/admin/graduate-employments/abc", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("abc")
	testsupport.AssertStatus(t, admincontrollers.NewAdminJobController(nil, nil, nil, nil).GetGraduateEmployment, ctx, http.StatusBadRequest)
}

func TestAdminJobController_GetGraduateEmployment_NotFound(t *testing.T) {
	gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
	gradRepo.On("FindByID", uint(1)).Return(nil, errors.New("not found"))

	req := httptest.NewRequest(http.MethodGet, "/api/admin/graduate-employments/1", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newAdminJobController(nil, nil, gradRepo, nil).GetGraduateEmployment, ctx, http.StatusNotFound)
	gradRepo.AssertExpectations(t)
}

func TestAdminJobController_GetGraduateEmployment_Success(t *testing.T) {
	gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
	entry := &models.GraduateEmployment{GraduateName: "Test User"}
	gradRepo.On("FindByID", uint(1)).Return(entry, nil)

	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodGet, "/api/admin/graduate-employments/1", nil), 1)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	ctrl := newAdminJobController(nil, nil, gradRepo, nil)
	ctrl.SetSchoolAccess(testsupport.NewUnrestrictedSchoolService(1))
	testsupport.AssertStatus(t, ctrl.GetGraduateEmployment, ctx, http.StatusOK)
	gradRepo.AssertExpectations(t)
}

// TestAdminJobController_GetGraduateEmployment_OtherSchoolDenied は
// 担当校を持つ管理者(先生)が他校の卒業生就職情報を単体取得できないことを検証する(#1157)。
// 一覧(GraduateEmployments)は schoolScope で絞られていたが、単体取得は素通りだった。
func TestAdminJobController_GetGraduateEmployment_OtherSchoolDenied(t *testing.T) {
	gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
	otherSchool := uint(9)
	entry := &models.GraduateEmployment{GraduateName: "他校の卒業生", SchoolID: &otherSchool}
	gradRepo.On("FindByID", uint(1)).Return(entry, nil)

	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodGet, "/api/admin/graduate-employments/1", nil), 1)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	ctrl := newAdminJobController(nil, nil, gradRepo, nil)
	ctrl.SetSchoolAccess(testsupport.NewRestrictedSchoolService(1, 5))
	testsupport.AssertStatus(t, ctrl.GetGraduateEmployment, ctx, http.StatusForbidden)
}

// TestAdminJobController_GetGraduateEmployment_OwnSchoolAllowed は担当校のものは取得できることを検証する。
func TestAdminJobController_GetGraduateEmployment_OwnSchoolAllowed(t *testing.T) {
	gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
	ownSchool := uint(5)
	entry := &models.GraduateEmployment{GraduateName: "自校の卒業生", SchoolID: &ownSchool}
	gradRepo.On("FindByID", uint(1)).Return(entry, nil)

	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodGet, "/api/admin/graduate-employments/1", nil), 1)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	ctrl := newAdminJobController(nil, nil, gradRepo, nil)
	ctrl.SetSchoolAccess(testsupport.NewRestrictedSchoolService(1, 5))
	testsupport.AssertStatus(t, ctrl.GetGraduateEmployment, ctx, http.StatusOK)
}

// TestAdminJobController_GetGraduateEmployment_SchoolAccessNotConfigured は
// SchoolService 未注入(DI漏れ)のとき fail-closed になることを検証する。
func TestAdminJobController_GetGraduateEmployment_SchoolAccessNotConfigured(t *testing.T) {
	gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
	gradRepo.On("FindByID", uint(1)).Return(&models.GraduateEmployment{}, nil)

	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodGet, "/api/admin/graduate-employments/1", nil), 1)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertStatus(t, newAdminJobController(nil, nil, gradRepo, nil).GetGraduateEmployment, ctx, http.StatusInternalServerError)
}

func TestAdminJobController_UpdateGraduateEmployment_Success(t *testing.T) {
	gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
	audit := &mocks.AuditLogServiceMock{}
	entry := &models.GraduateEmployment{GraduateName: "Test User", CompanyID: 1}
	gradRepo.On("FindByID", uint(1)).Return(entry, nil)
	gradRepo.On("Update", mock.Anything).Return(nil)
	audit.On("Record", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return()

	body, _ := json.Marshal(map[string]interface{}{"company_id": 1, "graduate_name": "Updated User"})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPut, "/api/admin/graduate-employments/1", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	ctrl := newAdminJobController(nil, nil, gradRepo, audit)
	ctrl.SetSchoolAccess(testsupport.NewUnrestrictedSchoolService(1))
	testsupport.AssertStatus(t, ctrl.UpdateGraduateEmployment, ctx, http.StatusOK)
	gradRepo.AssertExpectations(t)
}

// TestAdminJobController_UpdateGraduateEmployment_OtherSchoolDenied は
// 他校の卒業生就職情報を書き換えられないことを検証する(#1157)。
func TestAdminJobController_UpdateGraduateEmployment_OtherSchoolDenied(t *testing.T) {
	gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
	otherSchool := uint(9)
	gradRepo.On("FindByID", uint(1)).Return(&models.GraduateEmployment{SchoolID: &otherSchool}, nil)

	body, _ := json.Marshal(map[string]interface{}{"company_id": 1, "graduate_name": "改変"})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPut, "/api/admin/graduate-employments/1", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	ctrl := newAdminJobController(nil, nil, gradRepo, nil)
	ctrl.SetSchoolAccess(testsupport.NewRestrictedSchoolService(1, 5))
	testsupport.AssertStatus(t, ctrl.UpdateGraduateEmployment, ctx, http.StatusForbidden)
	gradRepo.AssertNotCalled(t, "Update", mock.Anything)
}

func TestAdminJobController_JobPositionAction_InvalidID(t *testing.T) {
	req := httptest.NewRequest(http.MethodPatch, "/api/admin/job-positions/abc/publish", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id", "action")
	ctx.SetParamValues("abc", "publish")
	testsupport.AssertStatus(t, admincontrollers.NewAdminJobController(nil, nil, nil, nil).JobPositionAction, ctx, http.StatusBadRequest)
}

func TestAdminJobController_JobPositionAction_NotFound(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	companyRepo.On("FindJobPositionByID", uint(1)).Return(nil, errors.New("not found"))

	req := httptest.NewRequest(http.MethodPatch, "/api/admin/job-positions/1/publish", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id", "action")
	ctx.SetParamValues("1", "publish")
	testsupport.AssertStatus(t, newAdminJobController(companyRepo, nil, nil, nil).JobPositionAction, ctx, http.StatusNotFound)
	companyRepo.AssertExpectations(t)
}

func TestAdminJobController_JobPositionAction_UnknownAction(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	position := &models.CompanyJobPosition{Title: "Engineer"}
	companyRepo.On("FindJobPositionByID", uint(1)).Return(position, nil)

	req := httptest.NewRequest(http.MethodPatch, "/api/admin/job-positions/1/unknown", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id", "action")
	ctx.SetParamValues("1", "unknown")
	testsupport.AssertStatus(t, newAdminJobController(companyRepo, nil, nil, nil).JobPositionAction, ctx, http.StatusBadRequest)
	companyRepo.AssertExpectations(t)
}

func TestAdminJobController_JobPositionAction_Publish_Success(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	audit := &mocks.AuditLogServiceMock{}
	position := &models.CompanyJobPosition{Title: "Engineer", CompanyID: 7}
	companyRepo.On("FindJobPositionByID", uint(1)).Return(position, nil)
	companyRepo.On("UpdateJobPosition", mock.Anything).Return(nil)
	audit.On("Record", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return()

	req := httptest.NewRequest(http.MethodPatch, "/api/admin/job-positions/1/publish", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id", "action")
	ctx.SetParamValues("1", "publish")
	testsupport.AssertStatus(t, newAdminJobController(companyRepo, nil, nil, audit).JobPositionAction, ctx, http.StatusOK)
	companyRepo.AssertExpectations(t)
}

// publish は企業の公開状態を見ない。
//
// 企業が未公開のまま求人を published にしても学生側クエリで弾かれるが、
// 63031850 で「FE が確認ダイアログで警告したうえで通す」製品判断が入っている。
// サーバ側だけ 409 にすると「続行しますか？」に OK しても必ず失敗する
// 死んだ UI になるため、ここでは止めない（#1074 レビュー指摘）。
func TestAdminJobController_JobPositionAction_PublishDoesNotCheckCompany(t *testing.T) {
	companyRepo := &mocks.CompanyRepositoryMock{}
	audit := &mocks.AuditLogServiceMock{}
	position := &models.CompanyJobPosition{Title: "Engineer", CompanyID: 7}
	companyRepo.On("FindJobPositionByID", uint(1)).Return(position, nil)
	companyRepo.On("UpdateJobPosition", mock.Anything).Return(nil)
	audit.On("Record", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return()

	req := httptest.NewRequest(http.MethodPatch, "/api/admin/job-positions/1/publish", nil)
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id", "action")
	ctx.SetParamValues("1", "publish")
	testsupport.AssertStatus(t, newAdminJobController(companyRepo, nil, nil, audit).JobPositionAction, ctx, http.StatusOK)
	companyRepo.AssertNotCalled(t, "FindByID", mock.Anything)
}

func TestAdminJobController_GraduateEmployments_Create_InvalidBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/admin/graduate-employments", bytes.NewBufferString("not-json"))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminJobController(nil, nil, nil, nil).CreateGraduateEmployment, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestAdminJobController_GraduateEmployments_Create_MissingCompanyID(t *testing.T) {
	body, _ := json.Marshal(map[string]string{"graduate_name": "Test"})
	req := httptest.NewRequest(http.MethodPost, "/api/admin/graduate-employments", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, admincontrollers.NewAdminJobController(nil, nil, nil, nil).CreateGraduateEmployment, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestAdminJobController_GraduateEmployments_Create_Success(t *testing.T) {
	gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
	audit := &mocks.AuditLogServiceMock{}
	gradRepo.On("Create", mock.Anything).Return(nil)
	audit.On("Record", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return()

	body, _ := json.Marshal(map[string]interface{}{"company_id": 1, "graduate_name": "Test User"})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPost, "/api/admin/graduate-employments", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctrl := newAdminJobController(nil, nil, gradRepo, audit)
	ctrl.SetSchoolAccess(testsupport.NewUnrestrictedSchoolService(1))
	testsupport.AssertStatus(t, ctrl.CreateGraduateEmployment, testsupport.NewCtx(req, rec), http.StatusOK)
	gradRepo.AssertExpectations(t)
}

// ---- 就職日（hired_at）の検証（SOCAIAGENT-778） ----

const hiredAtFormatMessage = "hired_at は YYYY-MM-DD で指定してください"

func postGraduateEmployment(t *testing.T, gradRepo *mocks.GraduateEmploymentRepositoryMock, audit *mocks.AuditLogServiceMock, payload map[string]interface{}) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(payload)
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPost, "/api/admin/graduate-employments", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctrl := newAdminJobController(nil, nil, gradRepo, audit)
	ctrl.SetSchoolAccess(testsupport.NewUnrestrictedSchoolService(1))
	ctx := testsupport.NewCtx(req, rec)
	if err := ctrl.CreateGraduateEmployment(ctx); err != nil {
		testsupport.Echo.HTTPErrorHandler(err, ctx)
	}
	return rec
}

func putGraduateEmployment(t *testing.T, gradRepo *mocks.GraduateEmploymentRepositoryMock, audit *mocks.AuditLogServiceMock, payload map[string]interface{}) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(payload)
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPut, "/api/admin/graduate-employments/1", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	ctrl := newAdminJobController(nil, nil, gradRepo, audit)
	ctrl.SetSchoolAccess(testsupport.NewUnrestrictedSchoolService(1))
	if err := ctrl.UpdateGraduateEmployment(ctx); err != nil {
		testsupport.Echo.HTTPErrorHandler(err, ctx)
	}
	return rec
}

func TestAdminJobController_GraduateEmployments_Create_InvalidHiredAt(t *testing.T) {
	for _, hiredAt := range []string{"2026/04/01", "2026-13-40", "2026-4-1"} {
		t.Run(hiredAt, func(t *testing.T) {
			gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
			audit := &mocks.AuditLogServiceMock{}
			rec := postGraduateEmployment(t, gradRepo, audit, map[string]interface{}{"company_id": 1, "hired_at": hiredAt})
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
			if !strings.Contains(rec.Body.String(), hiredAtFormatMessage) {
				t.Errorf("本文に %q が無い: %s", hiredAtFormatMessage, rec.Body.String())
			}
			// 保存しない
			gradRepo.AssertNotCalled(t, "Create", mock.Anything)
		})
	}
}

func TestAdminJobController_GraduateEmployments_Create_HiredAt(t *testing.T) {
	tests := []struct {
		name    string
		hiredAt string
		want    *time.Time
	}{
		{name: "正しい日付は保存する", hiredAt: "2026-04-01", want: ptrTime(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC))},
		{name: "前後に空白があっても保存する", hiredAt: " 2026-04-01 ", want: ptrTime(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC))},
		{name: "空は未設定", hiredAt: ""},
		{name: "空白だけも未設定", hiredAt: "  "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
			audit := &mocks.AuditLogServiceMock{}
			gradRepo.On("Create", mock.MatchedBy(func(e *models.GraduateEmployment) bool {
				if tt.want == nil {
					return e.HiredAt == nil
				}
				return e.HiredAt != nil && e.HiredAt.Equal(*tt.want)
			})).Return(nil)
			audit.On("Record", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return()

			rec := postGraduateEmployment(t, gradRepo, audit, map[string]interface{}{"company_id": 1, "hired_at": tt.hiredAt})
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
			}
			gradRepo.AssertExpectations(t)
		})
	}
}

func TestAdminJobController_UpdateGraduateEmployment_InvalidHiredAt(t *testing.T) {
	gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
	audit := &mocks.AuditLogServiceMock{}
	before := time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC)
	entry := &models.GraduateEmployment{GraduateName: "元の氏名", CompanyID: 1, HiredAt: ptrTime(before)}
	gradRepo.On("FindByID", uint(1)).Return(entry, nil)

	rec := putGraduateEmployment(t, gradRepo, audit, map[string]interface{}{"graduate_name": "新しい氏名", "hired_at": "2026/04/01"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), hiredAtFormatMessage) {
		t.Errorf("本文に %q が無い: %s", hiredAtFormatMessage, rec.Body.String())
	}
	// 何も変えず、保存もしない
	gradRepo.AssertNotCalled(t, "Update", mock.Anything)
	if entry.GraduateName != "元の氏名" {
		t.Errorf("氏名が変わった: %q", entry.GraduateName)
	}
	if entry.HiredAt == nil || !entry.HiredAt.Equal(before) {
		t.Errorf("就職日が変わった: %v", entry.HiredAt)
	}
}

func TestAdminJobController_UpdateGraduateEmployment_HiredAt(t *testing.T) {
	tests := []struct {
		name    string
		hiredAt string
		want    *time.Time
	}{
		{name: "正しい日付に変える", hiredAt: "2026-04-01", want: ptrTime(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC))},
		{name: "空なら未設定に戻す（今までと同じ）", hiredAt: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
			audit := &mocks.AuditLogServiceMock{}
			entry := &models.GraduateEmployment{GraduateName: "卒業生", CompanyID: 1, HiredAt: ptrTime(time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC))}
			gradRepo.On("FindByID", uint(1)).Return(entry, nil)
			gradRepo.On("Update", mock.MatchedBy(func(e *models.GraduateEmployment) bool {
				if tt.want == nil {
					return e.HiredAt == nil
				}
				return e.HiredAt != nil && e.HiredAt.Equal(*tt.want)
			})).Return(nil)
			audit.On("Record", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return()

			rec := putGraduateEmployment(t, gradRepo, audit, map[string]interface{}{"graduate_name": "卒業生", "hired_at": tt.hiredAt})
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
			}
			gradRepo.AssertExpectations(t)
		})
	}
}

func ptrTime(t time.Time) *time.Time { return &t }

// TestAdminJobController_CreateGraduateEmployment_StampsOwnSchool は、担当校を持つ管理者(先生)が
// 作成した卒業生就職情報に自校の school_id が入ることを検証する（#1157）。
//
// school_id が NULL のままだと、一覧(WHERE school_id = ?)にも単体取得にも現れず、
// 作成者自身が二度と参照できない行になる。
func TestAdminJobController_CreateGraduateEmployment_StampsOwnSchool(t *testing.T) {
	gradRepo := &mocks.GraduateEmploymentRepositoryMock{}
	audit := &mocks.AuditLogServiceMock{}
	gradRepo.On("Create", mock.MatchedBy(func(e *models.GraduateEmployment) bool {
		return e.SchoolID != nil && *e.SchoolID == 5
	})).Return(nil)
	audit.On("Record", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return()

	body, _ := json.Marshal(map[string]interface{}{"company_id": 1, "graduate_name": "自校の卒業生"})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPost, "/api/admin/graduate-employments", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctrl := newAdminJobController(nil, nil, gradRepo, audit)
	ctrl.SetSchoolAccess(testsupport.NewRestrictedSchoolService(1, 5))
	testsupport.AssertStatus(t, ctrl.CreateGraduateEmployment, testsupport.NewCtx(req, rec), http.StatusOK)
	gradRepo.AssertExpectations(t)
}

// TestAdminJobController_CreateGraduateEmployment_RejectsOtherSchool は、担当外の school_id を
// 指定した作成が 403 になることを検証する（#1157）。
func TestAdminJobController_CreateGraduateEmployment_RejectsOtherSchool(t *testing.T) {
	gradRepo := &mocks.GraduateEmploymentRepositoryMock{}

	body, _ := json.Marshal(map[string]interface{}{"company_id": 1, "graduate_name": "他校", "school_id": 9})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPost, "/api/admin/graduate-employments", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctrl := newAdminJobController(nil, nil, gradRepo, nil)
	ctrl.SetSchoolAccess(testsupport.NewRestrictedSchoolService(1, 5))
	testsupport.AssertStatus(t, ctrl.CreateGraduateEmployment, testsupport.NewCtx(req, rec), http.StatusForbidden)
	gradRepo.AssertNotCalled(t, "Create", mock.Anything)
}

// TestAdminJobController_CreateJobPosition_InheritsCompanyStatus は、
// 新規求人の公開状態が所属企業に追随することを検証する。
//
// DBデフォルトの draft のままだと、公開済み企業に管理者が求人を足しても
// 学生側のクエリ(data_status='published')に乗らず、別途 publish が必要になる（#1074）。
func TestAdminJobController_CreateJobPosition_InheritsCompanyStatus(t *testing.T) {
	tests := []struct {
		name          string
		companyStatus string
		wantStatus    string
	}{
		{name: "公開済み企業の求人は published で作られる", companyStatus: "published", wantStatus: "published"},
		{name: "未公開企業の求人は draft のまま", companyStatus: "draft", wantStatus: "draft"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			companyRepo := &mocks.CompanyRepositoryMock{}
			audit := &mocks.AuditLogServiceMock{}
			companyRepo.On("FindByID", uint(7)).
				Return(&models.Company{ID: 7, DataStatus: tt.companyStatus}, nil)

			var created *models.CompanyJobPosition
			companyRepo.On("CreateJobPosition", mock.Anything).
				Run(func(args mock.Arguments) {
					created = args.Get(0).(*models.CompanyJobPosition)
				}).Return(nil)
			audit.On("Record", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return()

			body, _ := json.Marshal(map[string]any{
				"company_id": 7, "title": "Engineer", "job_category_id": 3,
			})
			req := httptest.NewRequest(http.MethodPost, "/api/admin/job-positions", bytes.NewBuffer(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, newAdminJobController(companyRepo, nil, nil, audit).CreateJobPosition, testsupport.NewCtx(req, rec), http.StatusOK)

			if created == nil {
				t.Fatal("CreateJobPosition が呼ばれていない")
			}
			if created.DataStatus != tt.wantStatus {
				t.Errorf("DataStatus = %q, want %q", created.DataStatus, tt.wantStatus)
			}
		})
	}
}

// CreateJobPosition は企業を引けなければ作成しない。
//
// エラーを握り潰して継承をスキップすると DB デフォルトの draft で作られ、
// 「公開済み企業に足したのに学生に出ない」が無言で再発する（#1074 レビュー指摘 S5）。
// 存在しない company_id の求人が宙に浮くのも防ぐ。
func TestAdminJobController_CreateJobPosition_RejectsUnknownCompany(t *testing.T) {
	for _, tt := range []struct {
		name    string
		company *models.Company
		err     error
	}{
		{name: "企業が存在しない", company: nil, err: errors.New("record not found")},
		{name: "DB障害", company: nil, err: errors.New("connection refused")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			companyRepo := &mocks.CompanyRepositoryMock{}
			companyRepo.On("FindByID", uint(7)).Return(tt.company, tt.err)

			body, _ := json.Marshal(map[string]any{
				"company_id": 7, "title": "Engineer", "job_category_id": 3,
			})
			req := httptest.NewRequest(http.MethodPost, "/api/admin/job-positions", bytes.NewBuffer(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, newAdminJobController(companyRepo, nil, nil, nil).CreateJobPosition, testsupport.NewCtx(req, rec), http.StatusBadRequest)
			// 作成に進まないこと。
			companyRepo.AssertNotCalled(t, "CreateJobPosition", mock.Anything)
		})
	}
}

// TestAdminCompanyController_List_LimitCap は limit クエリの頭打ちを固定する(#1412)。
//
// 上限が無いと limit=1000000 のような値がそのままリポジトリへ渡り、DB と JSON 生成で
// タスクが詰まる。他の管理系コントローラー(user/school/organization)と同じ 100 に揃える。
func TestAdminCompanyController_List_LimitCap(t *testing.T) {
	tests := []struct {
		name      string
		query     string
		wantLimit int
	}{
		{name: "未指定は既定の50", query: "", wantLimit: 50},
		{name: "上限内はそのまま", query: "?limit=30", wantLimit: 30},
		{name: "上限ちょうど", query: "?limit=100", wantLimit: 100},
		{name: "上限超過は100へ頭打ち", query: "?limit=101", wantLimit: 100},
		{name: "極端な値も100へ頭打ち", query: "?limit=1000000", wantLimit: 100},
		{name: "0は既定の50", query: "?limit=0", wantLimit: 50},
		{name: "負値は既定の50", query: "?limit=-1", wantLimit: 50},
		{name: "数値以外は既定の50", query: "?limit=abc", wantLimit: 50},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mocks.CompanyRepositoryMock{}
			repo.On("ListActiveFiltered", tt.wantLimit, 0, "", "", "", "", "", mock.Anything).
				Return([]models.Company{}, int64(0), nil)

			req := httptest.NewRequest(http.MethodGet, "/api/admin/companies"+tt.query, nil)
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, newAdminCompanyController(repo, nil).List, testsupport.NewCtx(req, rec), http.StatusOK)
			repo.AssertExpectations(t)
		})
	}
}

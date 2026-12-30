package admin_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/services/organization"
	"Backend/internal/services/school"

	"github.com/stretchr/testify/mock"
)

// SOCAIAGENT-989: 先生・職員の管理機能（CSVエクスポートは pro のみ）のプランは、
// 担当校のうち最も高い有効なプランで判定する。担当校が0件（システム管理者）は学園の契約。
func TestAdminDashboardController_ExportCSV_PlanBySchools(t *testing.T) {
	str := func(s string) *string { return &s }
	past := time.Now().Add(-24 * time.Hour)
	sc := func(id uint, plan *string, end *time.Time) models.School {
		return models.School{ID: id, OrganizationID: 1, Plan: plan, ContractEndDate: end}
	}
	cases := []struct {
		name       string
		orgPlan    string
		schools    []models.School
		schoolsErr error
		wantCode   int // 200 相当は「エクスポートへ進んだ」（以降は userRepo のエラーで 500）
	}{
		{"学園は未契約・担当校が pro → 進める", "free", []models.School{sc(11, str("pro"), nil)}, nil, http.StatusInternalServerError},
		{"学園は未契約・担当校が standard → export 不可", "free", []models.School{sc(11, str("standard"), nil)}, nil, http.StatusForbidden},
		{"担当校の最も高いプランで判定する", "free", []models.School{sc(11, str("standard"), nil), sc(12, str("pro"), nil)}, nil, http.StatusInternalServerError},
		{"担当校の契約が空なら学園を引き継ぐ", "pro", []models.School{sc(11, nil, nil)}, nil, http.StatusInternalServerError},
		{"担当校の契約が期限切れなら学園の契約", "pro", []models.School{sc(11, str("standard"), &past)}, nil, http.StatusInternalServerError},
		{"期限切れで学園も未契約なら free", "free", []models.School{sc(11, str("pro"), &past)}, nil, http.StatusForbidden},
		{"担当校が0件は学園の契約（pro）", "pro", nil, nil, http.StatusInternalServerError},
		{"担当校が0件は学園の契約（free）", "free", nil, nil, http.StatusForbidden},
		{"担当校を取れなければ fail-closed", "pro", nil, errors.New("db error"), http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orgRepo := &mocks.OrganizationRepositoryMock{}
			orgRepo.On("FindMembershipByUserID", uint(42)).Return(&models.OrganizationMembership{OrganizationID: 1}, nil)
			orgRepo.On("FindByID", uint(1)).Return(&models.Organization{ID: 1, Status: models.OrgStatusActive, Plan: tc.orgPlan}, nil)
			schoolRepo := &mocks.SchoolRepositoryMock{}
			schoolRepo.On("ListSchoolsForAdmin", uint(42)).Return(tc.schools, tc.schoolsErr)
			userRepo := &mocks.UserRepositoryMock{}
			userRepo.On("ListUsersPaged", 10000, 0, "", mock.Anything).Return([]models.User{}, int64(0), errors.New("unrelated db error")).Maybe()
			ctrl := newAdminDashboardController(userRepo, nil, nil)
			ctrl.SetOrganizationService(organization.NewOrganizationService(orgRepo))
			ctrl.SetSchoolService(school.NewSchoolService(schoolRepo, nil))

			req := testsupport.WithSchoolFilter(testsupport.WithAdminUserID(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/export/csv", nil), 42), nil)
			testsupport.AssertStatus(t, ctrl.ExportCSV, testsupport.NewCtx(req, httptest.NewRecorder()), tc.wantCode)
		})
	}
}

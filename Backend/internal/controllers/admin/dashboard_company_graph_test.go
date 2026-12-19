package admin_test

// AdminDashboardController・AdminCompanyGraphControllerのHTTPハンドラーテスト
//
// 実行: cd Backend && go test ./internal/controllers/admin/... -run "AdminDashboard|AdminCompanyGraph" -v

import (
	"Backend/domain/repository"
	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/services/organization"
	"Backend/internal/services/school"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// ========== AdminDashboardController ==========

func newAdminDashboardController(
	userRepo *mocks.UserRepositoryMock,
	sessRepo *mocks.DashboardSessionRepoMock,
	repRepo *mocks.DashboardReportRepoMock,
) *admincontrollers.AdminDashboardController {
	return admincontrollers.NewAdminDashboardController(userRepo, sessRepo, repRepo)
}

// ---- UserSessions ----

func TestAdminDashboardController_UserSessions_InvalidID(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/users/abc/sessions", nil)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("abc")
	testsupport.AssertStatus(t, admincontrollers.NewAdminDashboardController(nil, nil, nil).UserSessions, c, http.StatusBadRequest)
}

func TestAdminDashboardController_UserSessions_SessionRepoError(t *testing.T) {
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/users/1/sessions", nil), 42)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")

	userRepo := &mocks.UserRepositoryMock{}
	userRepo.On("GetUserByID", uint(1)).Return(&models.User{Email: "user@example.com"}, nil)
	sessRepo := &mocks.DashboardSessionRepoMock{}
	sessRepo.On("ListFinishedSessionIDsByUser", uint(1)).Return([]uint{}, errors.New("db error"))
	ctrl := newAdminDashboardController(userRepo, sessRepo, nil)
	ctrl.SetSchoolService(testsupport.NewUnrestrictedSchoolService(42))
	testsupport.AssertStatus(t, ctrl.UserSessions, c, http.StatusInternalServerError)
	sessRepo.AssertExpectations(t)
}

func TestAdminDashboardController_UserSessions_Success(t *testing.T) {
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/users/2/sessions", nil), 42)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("2")

	now := time.Now()
	userRepo := &mocks.UserRepositoryMock{}
	userRepo.On("GetUserByID", uint(2)).Return(&models.User{Email: "user2@example.com"}, nil)
	sessRepo := &mocks.DashboardSessionRepoMock{}
	repRepo := &mocks.DashboardReportRepoMock{}
	sessRepo.On("ListFinishedSessionIDsByUser", uint(2)).Return([]uint{10, 11}, nil)
	repRepo.On("FindBySessionIDs", []uint{10, 11}).Return([]models.InterviewReport{
		{SessionID: 10, ScoresJSON: `{"logic":4,"specificity":3}`},
	}, nil)
	sessRepo.On("ListFinishedByUser", uint(2), 0).Return([]models.InterviewSession{
		{ID: 10, EndedAt: &now},
		{ID: 11, EndedAt: &now},
	}, nil)

	ctrl := newAdminDashboardController(userRepo, sessRepo, repRepo)
	ctrl.SetSchoolService(testsupport.NewUnrestrictedSchoolService(42))
	testsupport.AssertStatus(t, ctrl.UserSessions, c, http.StatusOK)

	var body map[string]any
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Contains(t, body, "sessions")
	sessRepo.AssertExpectations(t)
	repRepo.AssertExpectations(t)
}

// #984: school scope制限のあるadminは、担当校外のユーザーのセッションを閲覧できない(403)。
func TestAdminDashboardController_UserSessions_SchoolAccessDenied(t *testing.T) {
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/users/3/sessions", nil), 42)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("3")

	otherSchoolID := uint(99)
	userRepo := &mocks.UserRepositoryMock{}
	userRepo.On("GetUserByID", uint(3)).Return(&models.User{Email: "user3@example.com", SchoolID: &otherSchoolID}, nil)
	schoolRepo := &mocks.SchoolRepositoryMock{}
	schoolRepo.On("ListSchoolsForAdmin", uint(42)).Return([]models.School{{ID: 1}}, nil)
	// 対象学生の学園と一致する学校を返す（#1675 の学園一致検査を通す）。
	// ここで 403 になる理由は「担当校(1)に含まれない学校(99)だから」であり、学園不一致ではない。
	schoolRepo.On("FindByID", otherSchoolID).Return(&models.School{ID: otherSchoolID}, nil)

	ctrl := newAdminDashboardController(userRepo, nil, nil)
	ctrl.SetSchoolService(school.NewSchoolService(schoolRepo, nil))
	testsupport.AssertStatus(t, ctrl.UserSessions, c, http.StatusForbidden)
	userRepo.AssertExpectations(t)
}

func TestAdminDashboardController_UserSessions_ReportRepoError(t *testing.T) {
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/users/3/sessions", nil), 42)
	rec := httptest.NewRecorder()
	c := testsupport.NewCtx(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("3")

	userRepo := &mocks.UserRepositoryMock{}
	userRepo.On("GetUserByID", uint(3)).Return(&models.User{Email: "user3@example.com"}, nil)
	sessRepo := &mocks.DashboardSessionRepoMock{}
	repRepo := &mocks.DashboardReportRepoMock{}
	sessRepo.On("ListFinishedSessionIDsByUser", uint(3)).Return([]uint{20}, nil)
	repRepo.On("FindBySessionIDs", []uint{20}).Return([]models.InterviewReport{}, errors.New("db error"))
	ctrl := newAdminDashboardController(userRepo, sessRepo, repRepo)
	ctrl.SetSchoolService(testsupport.NewUnrestrictedSchoolService(42))
	testsupport.AssertStatus(t, ctrl.UserSessions, c, http.StatusInternalServerError)
}

// ---- ListUsers ----

func TestAdminDashboardController_ListUsers_UserRepoError(t *testing.T) {
	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/users", nil), nil)
	rec := httptest.NewRecorder()

	userRepo := &mocks.UserRepositoryMock{}
	userRepo.On("ListDashboardUsers", repository.DashboardUserSortRegisteredDesc, 25, 0, "", mock.Anything).Return([]models.User{}, int64(0), errors.New("db error"))
	testsupport.AssertStatus(t, newAdminDashboardController(userRepo, nil, nil).ListUsers, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
	userRepo.AssertExpectations(t)
}

func TestAdminDashboardController_ListUsers_Success(t *testing.T) {
	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/users?limit=10&page=1", nil), nil)
	rec := httptest.NewRecorder()

	users := []models.User{{ID: 1, Name: "テストユーザー", Email: "test@example.com"}}
	userRepo := &mocks.UserRepositoryMock{}
	sessRepo := &mocks.DashboardSessionRepoMock{}
	repRepo := &mocks.DashboardReportRepoMock{}

	userRepo.On("ListDashboardUsers", repository.DashboardUserSortRegisteredDesc, 10, 0, "", mock.Anything).Return(users, int64(1), nil)
	sessRepo.On("GetUserStatsBatch", []uint{1}).Return(map[uint]repositories.UserSessionStat{
		1: {UserID: 1, SessionCount: 3},
	}, nil)
	sessRepo.On("ListFinishedSessionIDsByUsers", []uint{1}).Return(map[uint][]uint{}, nil)
	repRepo.On("FindBySessionIDs", []uint(nil)).Return([]models.InterviewReport{}, nil)

	testsupport.AssertStatus(t, newAdminDashboardController(userRepo, sessRepo, repRepo).ListUsers, testsupport.NewCtx(req, rec), http.StatusOK)

	var body map[string]any
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, float64(1), body["total"])
	userRepo.AssertExpectations(t)
}

func TestAdminDashboardController_ListUsers_SessionStatError(t *testing.T) {
	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/users", nil), nil)
	rec := httptest.NewRecorder()

	users := []models.User{{ID: 1, Name: "ユーザー"}}
	userRepo := &mocks.UserRepositoryMock{}
	sessRepo := &mocks.DashboardSessionRepoMock{}

	userRepo.On("ListDashboardUsers", repository.DashboardUserSortRegisteredDesc, 25, 0, "", mock.Anything).Return(users, int64(1), nil)
	sessRepo.On("GetUserStatsBatch", []uint{1}).Return(nil, errors.New("db error"))
	testsupport.AssertStatus(t, newAdminDashboardController(userRepo, sessRepo, nil).ListUsers, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
}

// #1498: ListUsers の limit は httpapi.MaxListLimit(100)でクランプされる。
// IntQuery に戻すと limit=1000000 が ListDashboardUsers にそのまま渡り全件取得になるため、
// 本番ハンドラ経由でリポジトリに渡る値を固定する。
func TestAdminDashboardController_ListUsers_ClampsLimit(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantLimit  int
		wantOffset int
	}{
		{name: "未指定は既定値25", query: "", wantLimit: 25, wantOffset: 0},
		{name: "上限以下はそのまま", query: "?limit=10", wantLimit: 10, wantOffset: 0},
		{name: "上限超えは100にクランプ", query: "?limit=101", wantLimit: 100, wantOffset: 0},
		{name: "極端な値も100にクランプ", query: "?limit=1000000", wantLimit: 100, wantOffset: 0},
		{name: "offsetもクランプ後のlimitで計算する", query: "?limit=1000000&page=3", wantLimit: 100, wantOffset: 200},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/users"+tt.query, nil), nil)
			rec := httptest.NewRecorder()

			userRepo := &mocks.UserRepositoryMock{}
			sessRepo := &mocks.DashboardSessionRepoMock{}
			repRepo := &mocks.DashboardReportRepoMock{}
			userRepo.On("ListDashboardUsers", repository.DashboardUserSortRegisteredDesc, tt.wantLimit, tt.wantOffset, "", mock.Anything).Return([]models.User{}, int64(0), nil)
			sessRepo.On("GetUserStatsBatch", []uint{}).Return(map[uint]repositories.UserSessionStat{}, nil)
			repRepo.On("FindBySessionIDs", []uint(nil)).Return([]models.InterviewReport{}, nil)

			testsupport.AssertStatus(t, newAdminDashboardController(userRepo, sessRepo, repRepo).ListUsers, testsupport.NewCtx(req, rec), http.StatusOK)
			userRepo.AssertExpectations(t)
		})
	}
}

// SOCAIAGENT-955: 並び順はリポジトリへそのまま渡し、ページ内で並べ直さない。許可外の値は 400 でリポジトリを呼ばない。
func TestAdminDashboardController_ListUsers_Sort(t *testing.T) {
	tests := []struct {
		query    string
		wantSort repository.DashboardUserSort
	}{
		{query: "", wantSort: repository.DashboardUserSortRegisteredDesc},
		{query: "?sort=registered_desc", wantSort: repository.DashboardUserSortRegisteredDesc},
		{query: "?sort=avg_score_desc", wantSort: repository.DashboardUserSortAvgScoreDesc},
		{query: "?sort=avg_score_asc", wantSort: repository.DashboardUserSortAvgScoreAsc},
		{query: "?sort=session_count_desc", wantSort: repository.DashboardUserSortSessionCountDesc},
	}
	for _, tt := range tests {
		t.Run("ok"+tt.query, func(t *testing.T) {
			req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/users"+tt.query, nil), nil)
			rec := httptest.NewRecorder()
			// リポジトリが返した順（スコアの低い人が先）を、ページ内で並べ替えずにそのまま返す。
			users := []models.User{{ID: 2, Name: "低"}, {ID: 1, Name: "高"}}
			userRepo := &mocks.UserRepositoryMock{}
			sessRepo := &mocks.DashboardSessionRepoMock{}
			repRepo := &mocks.DashboardReportRepoMock{}
			userRepo.On("ListDashboardUsers", tt.wantSort, 25, 0, "", mock.Anything).Return(users, int64(2), nil)
			sessRepo.On("GetUserStatsBatch", []uint{2, 1}).Return(map[uint]repositories.UserSessionStat{}, nil)
			sessRepo.On("ListFinishedSessionIDsByUsers", []uint{2, 1}).Return(map[uint][]uint{1: {10}, 2: {20}}, nil)
			repRepo.On("FindBySessionIDs", mock.Anything).Return([]models.InterviewReport{
				{SessionID: 10, ScoresJSON: `{"a":5}`}, {SessionID: 20, ScoresJSON: `{"a":1}`},
			}, nil)

			testsupport.AssertStatus(t, newAdminDashboardController(userRepo, sessRepo, repRepo).ListUsers, testsupport.NewCtx(req, rec), http.StatusOK)
			var body struct {
				Users []struct {
					UserID uint `json:"user_id"`
				} `json:"users"`
			}
			assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			if assert.Len(t, body.Users, 2) {
				assert.Equal(t, []uint{2, 1}, []uint{body.Users[0].UserID, body.Users[1].UserID})
			}
			userRepo.AssertExpectations(t)
		})
	}

	for _, bad := range []string{"name_asc", "created_at", "avg_score_desc;DROP", "AVG_SCORE_DESC"} {
		t.Run("bad/"+bad, func(t *testing.T) {
			req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/users?sort="+url.QueryEscape(bad), nil), nil)
			rec := httptest.NewRecorder()
			userRepo := &mocks.UserRepositoryMock{}
			testsupport.AssertStatus(t, newAdminDashboardController(userRepo, nil, nil).ListUsers, testsupport.NewCtx(req, rec), http.StatusBadRequest)
			userRepo.AssertNotCalled(t, "ListDashboardUsers", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

// ---- ExportCSV / currentAdminPlan fail-closed (#985 CodeRabbit指摘) ----
// 組織解決に失敗した場合、entitlement.CurrentPlan()(DEFAULT_PLAN未設定時はPlanPro)へ
// フォールバックすると特権機能(CSVエクスポート)が一時障害で素通りしてしまうため、
// fail-closed(PlanFree=export不可)であることを確認する。

func TestAdminDashboardController_ExportCSV_AdminIDMissing_FailsClosed(t *testing.T) {
	repo := &mocks.OrganizationRepositoryMock{}
	ctrl := newAdminDashboardController(nil, nil, nil)
	ctrl.SetOrganizationService(organization.NewOrganizationService(repo))

	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/export/csv", nil), nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, ctrl.ExportCSV, testsupport.NewCtx(req, rec), http.StatusForbidden)
}

func TestAdminDashboardController_ExportCSV_OrgLookupError_FailsClosed(t *testing.T) {
	repo := &mocks.OrganizationRepositoryMock{}
	repo.On("FindMembershipByUserID", uint(42)).Return(nil, errors.New("db error"))
	ctrl := newAdminDashboardController(nil, nil, nil)
	ctrl.SetOrganizationService(organization.NewOrganizationService(repo))

	req := testsupport.WithSchoolFilter(testsupport.WithAdminUserID(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/export/csv", nil), 42), nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, ctrl.ExportCSV, testsupport.NewCtx(req, rec), http.StatusForbidden)
}

func TestAdminDashboardController_ExportCSV_OrgUnassigned_UsesGlobalDefault(t *testing.T) {
	orgRepo := &mocks.OrganizationRepositoryMock{}
	orgRepo.On("FindMembershipByUserID", uint(42)).Return(nil, nil)
	orgRepo.On("GetUserOrganizationID", uint(42)).Return(uint(0), nil)
	userRepo := &mocks.UserRepositoryMock{}
	userRepo.On("ListUsersPaged", 10000, 0, "", mock.Anything).Return([]models.User{}, int64(0), errors.New("unrelated db error"))
	ctrl := newAdminDashboardController(userRepo, nil, nil)
	ctrl.SetOrganizationService(organization.NewOrganizationService(orgRepo))

	req := testsupport.WithSchoolFilter(testsupport.WithAdminUserID(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/export/csv", nil), 42), nil)
	rec := httptest.NewRecorder()
	// orgID==0(プラットフォーム管理者)はCurrentPlan()(既定PlanPro)にフォールバックするため
	// export自体は許可される(fail-closedで403にはならない)。以降はuserRepoのエラーで500。
	testsupport.AssertStatus(t, ctrl.ExportCSV, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
}

// ---- ExportCSV ----

func TestAdminDashboardController_ExportCSV_UserRepoError(t *testing.T) {
	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/export/csv", nil), nil)
	rec := httptest.NewRecorder()

	userRepo := &mocks.UserRepositoryMock{}
	userRepo.On("ListUsersPaged", 10000, 0, "", mock.Anything).Return([]models.User{}, int64(0), errors.New("db error"))
	testsupport.AssertStatus(t, newAdminDashboardController(userRepo, nil, nil).ExportCSV, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
}

func TestAdminDashboardController_ExportCSV_Success(t *testing.T) {
	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/export/csv", nil), nil)
	rec := httptest.NewRecorder()

	users := []models.User{
		{ID: 1, Name: "田中 太郎", Email: "tanaka@example.com", TargetLevel: "新卒"},
	}
	userRepo := &mocks.UserRepositoryMock{}
	sessRepo := &mocks.DashboardSessionRepoMock{}
	repRepo := &mocks.DashboardReportRepoMock{}

	userRepo.On("ListUsersPaged", 10000, 0, "", mock.Anything).Return(users, int64(1), nil)
	sessRepo.On("GetUserStatsBatch", []uint{1}).Return(map[uint]repositories.UserSessionStat{}, nil)
	sessRepo.On("ListFinishedSessionIDsByUsers", []uint{1}).Return(map[uint][]uint{}, nil)
	repRepo.On("FindBySessionIDs", []uint(nil)).Return([]models.InterviewReport{}, nil)

	testsupport.AssertStatus(t, newAdminDashboardController(userRepo, sessRepo, repRepo).ExportCSV, testsupport.NewCtx(req, rec), http.StatusOK)

	assert.Equal(t, "text/csv; charset=utf-8", rec.Header().Get("Content-Type"))
	assert.Contains(t, rec.Body.String(), "田中 太郎")
}

// TestAdminDashboardController_ExportCSV_Dates_AreJST は、CSV の登録日・最終練習日を
// 日本時間で出すことを見る（SOCAIAGENT-779）。コンテナの TZ は UTC なので、以前は日本時間の
// 0:00〜8:59 の登録が前日になり、最終練習日も9時間手前になっていた。
// 入力の場所（タイムゾーン）を明示して渡すので、テストを動かすマシンの TZ には依らない。
func TestAdminDashboardController_ExportCSV_Dates_AreJST(t *testing.T) {
	jst := time.FixedZone("JST", 9*60*60)
	pst := time.FixedZone("PST", -8*60*60)
	utc1600 := time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC) // 日本時間 12/1 1:00
	tests := []struct {
		name        string
		createdAt   time.Time
		lastSession *time.Time
		wantCreated string
		wantLast    string
	}{
		{name: "UTC 16:00 は日本時間で翌日", createdAt: utc1600, lastSession: &utc1600, wantCreated: "2026-12-01", wantLast: "2026-12-01 01:00"},
		{name: "境界の直前（日本時間 23:59）", createdAt: time.Date(2026, 11, 30, 14, 59, 0, 0, time.UTC), wantCreated: "2026-11-30", wantLast: ""},
		{name: "境界（日本時間 0:00）", createdAt: time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC), wantCreated: "2026-12-01", wantLast: ""},
		{name: "日本時間の値でも同じ", createdAt: utc1600.In(jst), lastSession: ptrTimeOf(utc1600.In(jst)), wantCreated: "2026-12-01", wantLast: "2026-12-01 01:00"},
		{name: "別の場所の値でも同じ", createdAt: utc1600.In(pst), lastSession: ptrTimeOf(utc1600.In(pst)), wantCreated: "2026-12-01", wantLast: "2026-12-01 01:00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/export/csv", nil), nil)
			rec := httptest.NewRecorder()
			userRepo := &mocks.UserRepositoryMock{}
			sessRepo := &mocks.DashboardSessionRepoMock{}
			repRepo := &mocks.DashboardReportRepoMock{}
			userRepo.On("ListUsersPaged", 10000, 0, "", mock.Anything).
				Return([]models.User{{ID: 1, Name: "田中 太郎", CreatedAt: tt.createdAt}}, int64(1), nil)
			sessRepo.On("GetUserStatsBatch", []uint{1}).Return(map[uint]repositories.UserSessionStat{
				1: {UserID: 1, SessionCount: 3, LastSessionAt: tt.lastSession},
			}, nil)
			sessRepo.On("ListFinishedSessionIDsByUsers", []uint{1}).Return(map[uint][]uint{}, nil)
			repRepo.On("FindBySessionIDs", []uint(nil)).Return([]models.InterviewReport{}, nil)

			testsupport.AssertStatus(t, newAdminDashboardController(userRepo, sessRepo, repRepo).ExportCSV, testsupport.NewCtx(req, rec), http.StatusOK)

			rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(rec.Body.String(), "\xef\xbb\xbf"))).ReadAll()
			require.NoError(t, err)
			require.Len(t, rows, 2)
			assert.Equal(t, "登録日", rows[0][4])
			assert.Equal(t, "最終練習日", rows[0][6])
			assert.Equal(t, tt.wantCreated, rows[1][4], "登録日")
			assert.Equal(t, tt.wantLast, rows[1][6], "最終練習日")
		})
	}
}

func ptrTimeOf(t time.Time) *time.Time { return &t }

// ========== AdminCompanyGraphController ==========

func newAdminCompanyGraphController() *admincontrollers.AdminCompanyGraphController {
	return admincontrollers.NewAdminCompanyGraphController(nil, nil, nil, nil, nil)
}

// ---- TargetYear ----

func TestAdminCompanyGraphController_TargetYear_NoParam(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/admin/company-graph/target-year", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCompanyGraphController().TargetYear, testsupport.NewCtx(req, rec), http.StatusOK)

	var body map[string]int
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Greater(t, body["target_year"], 2000)
}

func TestAdminCompanyGraphController_TargetYear_WithYear(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/admin/company-graph/target-year?year=2023", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCompanyGraphController().TargetYear, testsupport.NewCtx(req, rec), http.StatusOK)

	var body map[string]int
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, 2023, body["target_year"])
}

// ---- Crawl (nil pipeline) ----

func TestAdminCompanyGraphController_Crawl_NilPipeline(t *testing.T) {
	// COMPANY_GRAPH_URL が未設定かつ pipeline が nil → 500
	req := httptest.NewRequest(http.MethodPost, "/api/admin/company-graph/crawl", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCompanyGraphController().Crawl, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
}

func TestAdminCompanyGraphController_Crawl_ExternalServiceError(t *testing.T) {
	// COMPANY_GRAPH_URL をモックサーバーで上書きしてエラーレスポンスをシミュレート
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":false,"error":"crawl failed","logs":"","target_year":2024}`))
	}))
	defer server.Close()

	t.Setenv("COMPANY_GRAPH_URL", server.URL)

	req := httptest.NewRequest(http.MethodPost, "/api/admin/company-graph/crawl", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newAdminCompanyGraphController().Crawl, testsupport.NewCtx(req, rec), http.StatusBadGateway)
}

func TestAdminCompanyGraphController_Crawl_ExternalServiceSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true,"logs":"done","target_year":2024,"nodes":{}}`))
	}))
	defer server.Close()

	t.Setenv("COMPANY_GRAPH_URL", server.URL)

	req := httptest.NewRequest(http.MethodPost, "/api/admin/company-graph/crawl", nil)
	rec := httptest.NewRecorder()

	// companyRepo/relationRepo が nil → upsertNodes/syncRelationsFromNodes は 0 を返す
	testsupport.AssertStatus(t, newAdminCompanyGraphController().Crawl, testsupport.NewCtx(req, rec), http.StatusOK)

	var body map[string]any
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, true, body["ok"])
}

// ---- 範囲の検証（SOCAIAGENT-782） ----

func TestAdminDashboardController_ListUsers_PageTooLarge(t *testing.T) {
	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/users?page=10001", nil), nil)
	rec := httptest.NewRecorder()
	userRepo := &mocks.UserRepositoryMock{}
	testsupport.AssertStatus(t, newAdminDashboardController(userRepo, nil, nil).ListUsers, testsupport.NewCtx(req, rec), http.StatusBadRequest)
	userRepo.AssertNotCalled(t, "ListUsersPaged", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func TestAdminInterviewController_ListSessions_PageTooLarge(t *testing.T) {
	req := testsupport.WithSchoolFilter(httptest.NewRequest(http.MethodGet, "/api/admin/interviews?page=10001", nil), nil)
	rec := httptest.NewRecorder()
	// サービスは nil。page の検証より先に呼ばれれば panic する
	c := admincontrollers.NewAdminInterviewController(nil, nil, nil)
	testsupport.AssertStatus(t, c.ListSessions, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestAdminCompanyGraphController_TargetYear_Validation(t *testing.T) {
	tests := []struct {
		name       string
		year       string
		wantStatus int
		wantYear   int
	}{
		{name: "下限", year: "1900", wantStatus: http.StatusOK, wantYear: 1900},
		{name: "上限", year: "2100", wantStatus: http.StatusOK, wantYear: 2100},
		{name: "下限-1", year: "1899", wantStatus: http.StatusBadRequest},
		{name: "上限+1", year: "2101", wantStatus: http.StatusBadRequest},
		{name: "大きすぎる値", year: "99999999", wantStatus: http.StatusBadRequest},
		{name: "数字でない", year: "abc", wantStatus: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/admin/company-graph/target-year?year="+tt.year, nil)
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, newAdminCompanyGraphController().TargetYear, testsupport.NewCtx(req, rec), tt.wantStatus)
			if tt.wantStatus == http.StatusOK {
				var body map[string]int
				assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
				assert.Equal(t, tt.wantYear, body["target_year"])
			}
		})
	}
}

// クロールの本文の year も、範囲外ならクロールを始める前に 400 にする。
// pipeline は nil なので、検証を通り抜ければ 500 になる
func TestAdminCompanyGraphController_Crawl_InvalidYear(t *testing.T) {
	for _, year := range []string{"1899", "2101", "99999999"} {
		t.Run(year, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/admin/company-graph/crawl", strings.NewReader(`{"year":`+year+`}`))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, newAdminCompanyGraphController().Crawl, testsupport.NewCtx(req, rec), http.StatusBadRequest)
		})
	}
}

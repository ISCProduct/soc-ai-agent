package admin_test

import (
	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/services/school"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/mock"
)

// newSchoolMemberCtx は :id / :user_id を持つ echo.Context を作る。
func newSchoolMemberCtx(req *http.Request, schoolID, userID string) (echo.Context, *httptest.ResponseRecorder) {
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	if userID == "" {
		ctx.SetParamNames("id")
		ctx.SetParamValues(schoolID)
	} else {
		ctx.SetParamNames("id", "user_id")
		ctx.SetParamValues(schoolID, userID)
	}
	return ctx, rec
}

// TestAdminSchoolController_AddMember_OtherSchoolDenied は、担当校を持つ管理者(先生)が
// 他校へメンバーを追加できないことを検証する（#1157）。
//
// ここが無検証だと、自分を他校の担当に追加して他校の生徒データを
// 「正規の担当」として閲覧できてしまう（学校スコープの修正が2リクエストで無効化される）。
func TestAdminSchoolController_AddMember_OtherSchoolDenied(t *testing.T) {
	repo := &mocks.SchoolRepositoryMock{}
	repo.On("ListSchoolsForAdmin", uint(1)).
		Return([]models.School{{ID: 5, Name: "担当校"}}, nil)

	body, _ := json.Marshal(map[string]any{"user_id": 1})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPost, "/api/admin/schools/9/members", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	ctx, _ := newSchoolMemberCtx(req, "9", "")

	ctrl := admincontrollers.NewAdminSchoolController(school.NewSchoolService(repo, nil))
	testsupport.AssertStatus(t, ctrl.AddMember, ctx, http.StatusForbidden)
	repo.AssertNotCalled(t, "AddMember", mock.Anything)
}

// stubUserReader は担当校割当の学園一致チェック用。
// 引数の ID で引く。無視すると AddMember が誤った ID を渡しても気づけない。
type stubUserReader struct{ user *models.User }

func (s stubUserReader) GetUserByID(id uint) (*models.User, error) {
	if s.user == nil || s.user.ID != id {
		return nil, nil
	}
	return s.user, nil
}

// TestAdminSchoolController_AddMember_OwnSchoolAllowed は担当校への追加は通ることを検証する。
func TestAdminSchoolController_AddMember_OwnSchoolAllowed(t *testing.T) {
	repo := &mocks.SchoolRepositoryMock{}
	repo.On("ListSchoolsForAdmin", uint(1)).
		Return([]models.School{{ID: 5, Name: "担当校"}}, nil)
	// 対象も担当校を持つ管理者（無制限管理者の降格ではない）
	repo.On("ListSchoolsForAdmin", uint(2)).
		Return([]models.School{{ID: 6, Name: "別の担当校"}}, nil)
	repo.On("FindByID", uint(5)).Return(&models.School{ID: 5, Name: "担当校", OrganizationID: 7}, nil) // 学園は非ゼロの同値。0同士だと比較しない実装でも通る
	repo.On("AddMember", mock.MatchedBy(func(m *models.AdminSchoolMembership) bool {
		return m.UserID == 2 && m.SchoolID == 5
	})).Return(nil)

	body, _ := json.Marshal(map[string]any{"user_id": 2})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPost, "/api/admin/schools/5/members", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	ctx, _ := newSchoolMemberCtx(req, "5", "")

	// 担当校割当は対象ユーザーの学園と学校の学園が一致することを要求する（#1675）。
	ctrl := admincontrollers.NewAdminSchoolController(
		school.NewSchoolService(repo, stubUserReader{user: &models.User{ID: 2, OrganizationID: 7}}))
	testsupport.AssertStatus(t, ctrl.AddMember, ctx, http.StatusCreated)
	repo.AssertExpectations(t)
}

// TestAdminSchoolController_AddMember_UnrestrictedBootstrap は、無制限管理者が
// 担当校を持たないユーザーへ初回の担当を割り当てられることを検証する（#1157）。
//
// ここが塞がると担当校の初回割当（唯一のブートストラップ経路）が不可能になる。
// targetRestricted のチェックが `if callerRestricted` の外へ出る回帰を検出する。
func TestAdminSchoolController_AddMember_UnrestrictedBootstrap(t *testing.T) {
	repo := &mocks.SchoolRepositoryMock{}
	repo.On("ListSchoolsForAdmin", uint(1)).Return([]models.School{}, nil) // 呼び出し元=無制限
	repo.On("FindByID", uint(5)).Return(&models.School{ID: 5, Name: "A校", OrganizationID: 7}, nil)
	repo.On("AddMember", mock.MatchedBy(func(m *models.AdminSchoolMembership) bool {
		return m.UserID == 50 && m.SchoolID == 5
	})).Return(nil)

	body, _ := json.Marshal(map[string]any{"user_id": 50})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPost, "/api/admin/schools/5/members", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	ctx, _ := newSchoolMemberCtx(req, "5", "")

	// 担当校割当は対象ユーザーの学園と学校の学園が一致することを要求する（#1675）。
	ctrl := admincontrollers.NewAdminSchoolController(
		school.NewSchoolService(repo, stubUserReader{user: &models.User{ID: 50, OrganizationID: 7}}))
	testsupport.AssertStatus(t, ctrl.AddMember, ctx, http.StatusCreated)
	repo.AssertExpectations(t)
}

// TestAdminSchoolController_AddMember_UnrestrictedCannotAddSelf は、無制限管理者が
// 自分を担当校へ追加して自分自身を降格させられないことを検証する（#1157）。
//
// 降格すると最後の担当校を自分では外せず、他に無制限管理者が居なければ
// 手SQL以外に復旧手段が無くなる。
func TestAdminSchoolController_AddMember_UnrestrictedCannotAddSelf(t *testing.T) {
	repo := &mocks.SchoolRepositoryMock{}
	repo.On("ListSchoolsForAdmin", uint(1)).Return([]models.School{}, nil)
	repo.On("FindByID", uint(5)).Return(&models.School{ID: 5, Name: "A校"}, nil)

	body, _ := json.Marshal(map[string]any{"user_id": 1})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPost, "/api/admin/schools/5/members", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	ctx, _ := newSchoolMemberCtx(req, "5", "")

	ctrl := admincontrollers.NewAdminSchoolController(school.NewSchoolService(repo, nil))
	testsupport.AssertStatus(t, ctrl.AddMember, ctx, http.StatusForbidden)
	repo.AssertNotCalled(t, "AddMember", mock.Anything)
}

// TestAdminSchoolController_RemoveMember_LastSchoolDenied は、対象の担当校が0件になる削除を
// 拒否することを検証する（#1157）。
//
// ResolveAdminAccess は担当校0件を「無制限のプラットフォーム管理者」として扱うため、
// 最後の担当校を外すと権限剥奪のつもりが全校アクセスへの昇格になる。
func TestAdminSchoolController_RemoveMember_LastSchoolDenied(t *testing.T) {
	repo := &mocks.SchoolRepositoryMock{}
	// 呼び出し元も対象もA校のみ担当（制限admin同士）
	repo.On("ListSchoolsForAdmin", uint(1)).Return([]models.School{{ID: 5, Name: "担当校"}}, nil)
	repo.On("ListSchoolsForAdmin", uint(7)).Return([]models.School{{ID: 5, Name: "担当校"}}, nil)

	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodDelete, "/api/admin/schools/5/members/7", nil), 1)
	ctx, _ := newSchoolMemberCtx(req, "5", "7")

	ctrl := admincontrollers.NewAdminSchoolController(school.NewSchoolService(repo, nil))
	testsupport.AssertStatus(t, ctrl.RemoveMember, ctx, http.StatusForbidden)
	repo.AssertNotCalled(t, "RemoveMember", mock.Anything, mock.Anything)
}

// TestAdminSchoolController_RemoveMember_UnrestrictedCanRemoveLastSchool は、
// 無制限管理者は最後の担当校を解除できることを検証する（#1157）。
//
// ResolveAdminAccess は is_admin を見ないため、ここを止めると
// 「先に is_admin を解除する」という回避手順が存在せず、退職した先生の担当を
// API から外せなくなる（締めすぎ）。昇格が成立するのは制限adminが実行する場合だけ。
func TestAdminSchoolController_RemoveMember_UnrestrictedCanRemoveLastSchool(t *testing.T) {
	repo := &mocks.SchoolRepositoryMock{}
	repo.On("ListSchoolsForAdmin", uint(1)).Return([]models.School{}, nil) // 呼び出し元=無制限
	repo.On("RemoveMember", uint(7), uint(5)).Return(nil)

	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodDelete, "/api/admin/schools/5/members/7", nil), 1)
	ctx, _ := newSchoolMemberCtx(req, "5", "7")

	ctrl := admincontrollers.NewAdminSchoolController(school.NewSchoolService(repo, nil))
	testsupport.AssertStatus(t, ctrl.RemoveMember, ctx, http.StatusOK)
	repo.AssertExpectations(t)
}

// TestAdminSchoolController_AddMember_CannotDemotePlatformAdmin は、制限adminが
// 無制限管理者を自校へ追加して降格させられないことを検証する（#1157）。
//
// 降格後は担当校1件になり、最後の担当校は制限adminからは解除できないため、
// 無制限管理者を恒久的に自校へ閉じ込められてしまう。
func TestAdminSchoolController_AddMember_CannotDemotePlatformAdmin(t *testing.T) {
	repo := &mocks.SchoolRepositoryMock{}
	repo.On("ListSchoolsForAdmin", uint(1)).Return([]models.School{{ID: 5, Name: "担当校"}}, nil)
	repo.On("ListSchoolsForAdmin", uint(99)).Return([]models.School{}, nil) // 対象=無制限管理者

	body, _ := json.Marshal(map[string]any{"user_id": 99})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPost, "/api/admin/schools/5/members", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	ctx, _ := newSchoolMemberCtx(req, "5", "")

	ctrl := admincontrollers.NewAdminSchoolController(school.NewSchoolService(repo, nil))
	testsupport.AssertStatus(t, ctrl.AddMember, ctx, http.StatusForbidden)
	repo.AssertNotCalled(t, "AddMember", mock.Anything)
}

// TestAdminSchoolController_RemoveMember_KeepsOtherSchools は、担当校が複数ある管理者からの
// 1校の解除は通ることを検証する（0件にならないため昇格しない）。
func TestAdminSchoolController_RemoveMember_KeepsOtherSchools(t *testing.T) {
	repo := &mocks.SchoolRepositoryMock{}
	// 呼び出し元も制限admin（無制限管理者なら別テストのとおり常に解除できる）
	repo.On("ListSchoolsForAdmin", uint(1)).Return([]models.School{{ID: 5, Name: "A校"}}, nil)
	repo.On("ListSchoolsForAdmin", uint(7)).
		Return([]models.School{{ID: 5, Name: "A校"}, {ID: 6, Name: "B校"}}, nil)
	repo.On("RemoveMember", uint(7), uint(5)).Return(nil)

	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodDelete, "/api/admin/schools/5/members/7", nil), 1)
	ctx, _ := newSchoolMemberCtx(req, "5", "7")

	ctrl := admincontrollers.NewAdminSchoolController(school.NewSchoolService(repo, nil))
	testsupport.AssertStatus(t, ctrl.RemoveMember, ctx, http.StatusOK)
	repo.AssertExpectations(t)
}

// TestAdminUserController_Update_RestrictedCannotGrantAdmin は、担当校を持つ管理者(先生)が
// is_admin を付与できないことを検証する（#1157）。
//
// 自校の生徒に is_admin を付けると、その生徒は担当校0件 = 無制限管理者として扱われ、
// そのアカウントでログインすれば全校のデータへ到達できてしまう。
func TestAdminUserController_Update_RestrictedCannotGrantAdmin(t *testing.T) {
	schoolRepo := &mocks.SchoolRepositoryMock{}
	schoolRepo.On("ListSchoolsForAdmin", uint(1)).
		Return([]models.School{{ID: 5, Name: "担当校"}}, nil)

	userRepo := &mocks.UserRepositoryMock{}
	schoolID := uint(5)
	userRepo.On("GetUserByID", uint(20)).
		Return(&models.User{ID: 20, SchoolID: &schoolID}, nil)
	// 対象ユーザーの学園と一致する学校を返す（#1675 の学園一致検査を通す）。
	// 403 の理由は is_admin 付与の禁止であり、学園不一致ではない。
	schoolRepo.On("FindByID", schoolID).Return(&models.School{ID: schoolID}, nil)

	body, _ := json.Marshal(map[string]any{"is_admin": true})
	req := testsupport.WithAdminUserID(httptest.NewRequest(http.MethodPut, "/api/admin/users/20", bytes.NewReader(body)), 1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx := testsupport.NewCtx(req, rec)
	ctx.SetParamNames("id")
	ctx.SetParamValues("20")

	ctrl := admincontrollers.NewAdminUserController(userRepo, nil)
	ctrl.SetSchoolService(school.NewSchoolService(schoolRepo, nil))
	testsupport.AssertStatus(t, ctrl.Update, ctx, http.StatusForbidden)
	userRepo.AssertNotCalled(t, "AdminUpdateUser", mock.Anything, mock.Anything, mock.Anything)
}

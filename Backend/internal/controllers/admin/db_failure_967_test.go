package admin_test

import (
	"net/http"
	"testing"

	admincontrollers "Backend/internal/controllers/admin"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/models"
	"Backend/internal/repositories"
	"Backend/internal/repositories/repotest"
	"Backend/internal/services/interview"
)

// 管理画面で利用者・面接セッションの取得中に DB が落ちたら 500（以前は 404 user not found / session not found。SOCAIAGENT-967）。
func TestAdmin_利用者の取得でDB障害は500(t *testing.T) {
	db := repotest.ClosedDB(t)
	userRepo := repositories.NewUserRepository(db)

	t.Run("ダッシュボードの利用者のセッション", func(t *testing.T) {
		ctx, _ := adminCtx(http.MethodGet, "/api/admin/dashboard/users/1/sessions", "")
		testsupport.AssertInternalError(t, admincontrollers.NewAdminDashboardController(userRepo, nil, nil).UserSessions, ctx)
	})

	t.Run("面接の動画一覧（担当校の確認で利用者を引く）", func(t *testing.T) {
		sessions := &mocks.InterviewSessionRepositoryMock{}
		sessions.On("FindByID", uint(1)).Return(&models.InterviewSession{ID: 1, UserID: 7}, nil)
		ctrl := admincontrollers.NewAdminInterviewController(nil, nil, nil)
		ctrl.SetSchoolAccess(userRepo, sessions, testsupport.NewUnrestrictedSchoolService(1))
		ctx, _ := adminCtx(http.MethodGet, "/api/admin/interviews/1/videos", "")
		testsupport.AssertInternalError(t, ctrl.ListVideos, ctx)
	})

	t.Run("面接の動画一覧（セッションを引く）", func(t *testing.T) {
		ctrl := admincontrollers.NewAdminInterviewController(nil, nil, nil)
		ctrl.SetSchoolAccess(userRepo, repositories.NewInterviewSessionRepository(db), testsupport.NewUnrestrictedSchoolService(1))
		ctx, _ := adminCtx(http.MethodGet, "/api/admin/interviews/1/videos", "")
		testsupport.AssertInternalError(t, ctrl.ListVideos, ctx)
	})

	t.Run("面接のシャドー採点（セッションを引く）", func(t *testing.T) {
		ctrl := admincontrollers.NewAdminInterviewController(&interview.InterviewService{}, nil, nil)
		ctrl.SetSchoolAccess(userRepo, repositories.NewInterviewSessionRepository(db), testsupport.NewUnrestrictedSchoolService(1))
		ctx, _ := adminCtx(http.MethodGet, "/api/admin/interviews/1/shadow-score", "")
		testsupport.AssertInternalError(t, ctrl.ShadowScore, ctx)
	})
}

package user_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"Backend/internal/controllers/testsupport"
	usercontrollers "Backend/internal/controllers/user"
	"Backend/internal/repositories"
	"Backend/internal/repositories/repotest"
	"Backend/internal/services/teacher"
)

// 案内を閉じるときに DB が落ちたら 500（以前は 404 案内が見つかりません。SOCAIAGENT-967）。
func TestStudentGuidance_Dismiss_DB障害は500(t *testing.T) {
	db := repotest.ClosedDB(t)
	ctrl := usercontrollers.NewStudentGuidanceController(teacher.NewGuidanceService(repositories.NewTeacherStudentGuidanceRepository(db), nil))
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodPost, "/api/user/guidances/1/dismiss", nil), 1)
	ctx := testsupport.NewCtx(req, httptest.NewRecorder())
	ctx.SetParamNames("id")
	ctx.SetParamValues("1")
	testsupport.AssertInternalError(t, ctrl.Dismiss, ctx)
}

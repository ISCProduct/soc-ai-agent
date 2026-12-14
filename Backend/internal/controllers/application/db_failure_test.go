package application_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	applicationcontrollers "Backend/internal/controllers/application"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/repositories"
	"Backend/internal/repositories/repotest"
	applicationsvc "Backend/internal/services/application"
)

// 応募の登録で DB が落ちたら 500（以前は 400 で DB の文言を返していた。SOCAIAGENT-967）。
// サービス・リポジトリはモックせず、接続を閉じた DB で本番と同じ経路を通す。
func TestApplicationController_Apply_DB障害は500(t *testing.T) {
	db := repotest.ClosedDB(t)
	svc := applicationsvc.NewApplicationService(repositories.NewUserApplicationStatusRepository(db), repositories.NewUserCompanyMatchRepository(db), nil)

	req := httptest.NewRequest(http.MethodPost, "/api/applications", strings.NewReader(`{"company_id":2,"match_id":3}`))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertInternalError(t, applicationcontrollers.NewApplicationController(svc).Apply, testsupport.NewCtx(req, rec))
}

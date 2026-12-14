package resume_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	resumecontrollers "Backend/internal/controllers/resume"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/repositories"
	"Backend/internal/repositories/repotest"
	"Backend/internal/services/resume"

	"github.com/labstack/echo/v4"
)

// 書類のファイルの取得で DB が落ちたら 500（以前は 404 で DB の文言を返していた。SOCAIAGENT-967）。
func TestResumeController_ファイルの取得でDB障害は500(t *testing.T) {
	db := repotest.ClosedDB(t)
	ctrl := resumecontrollers.NewResumeController(resume.NewResumeService(repositories.NewResumeRepository(db), t.TempDir(), nil))
	for _, tc := range []struct {
		name    string
		path    string
		handler func(echo.Context) error
	}{
		{"注釈PDF", "/api/resumes/annotated?document_id=1", ctrl.Annotated},
		{"元の書類", "/api/resume/document?document_id=1", ctrl.Document},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, tc.path, nil), 1)
			testsupport.AssertInternalError(t, tc.handler, testsupport.NewCtx(req, httptest.NewRecorder()))
		})
	}
}

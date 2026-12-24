package github_test

// SOCAIAGENT-1078: Service の番兵エラーを文脈付きで包んで返しても、応答のステータスが変わらないこと。

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	githubcontrollers "Backend/internal/controllers/github"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/services/github"

	"github.com/stretchr/testify/mock"
)

func TestGitHubController_SyncAndWait_プロフィール無しは包んでも404(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"そのまま", github.ErrProfileNotFound},
		{"発生元と同じ包み方", fmt.Errorf("%w for user %d", github.ErrProfileNotFound, 1)},
		{"さらに包んだ", fmt.Errorf("ctx: %w", fmt.Errorf("%w for user %d", github.ErrProfileNotFound, 1))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &mocks.GitHubServiceMock{}
			svc.On("SyncUserData", mock.Anything, uint(1), true).Return(tc.err)
			req := testsupport.WithUserID(httptest.NewRequest(http.MethodPost, "/api/github/sync/wait", nil), 1)
			testsupport.AssertStatus(t, githubcontrollers.NewGitHubController(svc, nil).SyncAndWait, testsupport.NewCtx(req, httptest.NewRecorder()), http.StatusNotFound)
			svc.AssertExpectations(t)
		})
	}
}

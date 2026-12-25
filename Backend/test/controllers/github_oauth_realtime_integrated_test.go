package controllers_test

// GitHub・OAuth・Realtime・IntegratedProfileコントローラーのHTTPハンドラーテスト
//
// 実行: cd Backend && go test ./test/controllers/... -run "GitHub|OAuth|Realtime|Integrated" -v

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	authcontrollers "Backend/internal/controllers/auth"
	githubcontrollers "Backend/internal/controllers/github"
	interviewcontrollers "Backend/internal/controllers/interview"
	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	usercontrollers "Backend/internal/controllers/user"
	"Backend/internal/middleware"
	"Backend/internal/models"
	authsvc "Backend/internal/services/auth"
	"Backend/internal/services/flywheel"
	githubservice "Backend/internal/services/github"
	interviewsvc "Backend/internal/services/interview"
	"Backend/internal/services/shared"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	tmock "github.com/stretchr/testify/mock"
)

// ========== GitHubController ==========

func newGitHubController(gh *mocks.GitHubServiceMock, ss *mocks.SkillScoreServiceMock) *githubcontrollers.GitHubController {
	return githubcontrollers.NewGitHubController(gh, ss)
}

// ---- GetProfile ----

func TestGitHubController_GetProfile_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/github/profile", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newGitHubController(nil, nil).GetProfile, testsupport.NewCtx(req, rec), http.StatusUnauthorized)
}

func TestGitHubController_GetProfile_NotFound(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/github/profile", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()

	gh := &mocks.GitHubServiceMock{}
	gh.On("GetProfile", uint(1)).Return(nil, nil)
	testsupport.AssertStatus(t, newGitHubController(gh, nil).GetProfile, testsupport.NewCtx(req, rec), http.StatusNotFound)
	gh.AssertExpectations(t)
}

func TestGitHubController_GetProfile_ServiceError(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/github/profile", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()

	gh := &mocks.GitHubServiceMock{}
	gh.On("GetProfile", uint(1)).Return(nil, errors.New("db error"))
	testsupport.AssertStatus(t, newGitHubController(gh, nil).GetProfile, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
}

func TestGitHubController_GetProfile_Success(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/github/profile", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()

	gh := &mocks.GitHubServiceMock{}
	gh.On("GetProfile", uint(1)).Return(&models.GitHubProfile{UserID: 1, GitHubLogin: "testuser"}, nil)
	gh.On("GetRepositories", uint(1)).Return([]models.GitHubRepo{}, nil)
	gh.On("GetLanguageStats", uint(1)).Return([]models.GitHubLanguageStat{}, nil)
	testsupport.AssertStatus(t, newGitHubController(gh, nil).GetProfile, testsupport.NewCtx(req, rec), http.StatusOK)

	var body map[string]any
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Contains(t, body, "profile")
	assert.Contains(t, body, "repositories")
	assert.Contains(t, body, "language_stats")
	gh.AssertExpectations(t)
}

// ---- Sync ----

func TestGitHubController_Sync_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/github/sync", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newGitHubController(nil, nil).Sync, testsupport.NewCtx(req, rec), http.StatusUnauthorized)
}

func TestGitHubController_Sync_ProfileNotFound(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/github/sync", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()

	gh := &mocks.GitHubServiceMock{}
	gh.On("GetProfile", uint(1)).Return(nil, nil)
	testsupport.AssertStatus(t, newGitHubController(gh, nil).Sync, testsupport.NewCtx(req, rec), http.StatusNotFound)
}

func TestGitHubController_Sync_Success(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/github/sync", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()

	gh := &mocks.GitHubServiceMock{}
	gh.On("GetProfile", uint(1)).Return(&models.GitHubProfile{UserID: 1}, nil)
	gh.On("TriggerAsyncSync", uint(1), false).Return()
	testsupport.AssertStatus(t, newGitHubController(gh, nil).Sync, testsupport.NewCtx(req, rec), http.StatusOK)
	gh.AssertExpectations(t)
}

// ---- SyncAndWait ----

func TestGitHubController_SyncAndWait_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/github/sync/wait", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newGitHubController(nil, nil).SyncAndWait, testsupport.NewCtx(req, rec), http.StatusUnauthorized)
}

func TestGitHubController_SyncAndWait_ServiceError(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/github/sync/wait", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()

	gh := &mocks.GitHubServiceMock{}
	gh.On("SyncUserData", tmock.Anything, uint(1), true).Return(errors.New("network error"))
	testsupport.AssertStatus(t, newGitHubController(gh, nil).SyncAndWait, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
}

func TestGitHubController_SyncAndWait_Success(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/github/sync/wait", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()

	gh := &mocks.GitHubServiceMock{}
	gh.On("SyncUserData", tmock.Anything, uint(1), true).Return(nil)
	testsupport.AssertStatus(t, newGitHubController(gh, nil).SyncAndWait, testsupport.NewCtx(req, rec), http.StatusOK)
	gh.AssertExpectations(t)
}

// ---- GetSkills ----

func TestGitHubController_GetSkills_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/github/skills", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newGitHubController(nil, nil).GetSkills, testsupport.NewCtx(req, rec), http.StatusUnauthorized)
}

func TestGitHubController_GetSkills_Success(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/github/skills", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()

	ss := &mocks.SkillScoreServiceMock{}
	ss.On("GetScores", uint(1)).Return([]models.SkillScore{{UserID: 1}}, nil)
	testsupport.AssertStatus(t, newGitHubController(nil, ss).GetSkills, testsupport.NewCtx(req, rec), http.StatusOK)
	ss.AssertExpectations(t)
}

func TestGitHubController_GetSkills_ServiceError(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/github/skills", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()

	ss := &mocks.SkillScoreServiceMock{}
	ss.On("GetScores", uint(1)).Return([]models.SkillScore{}, errors.New("db error"))
	testsupport.AssertStatus(t, newGitHubController(nil, ss).GetSkills, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
}

// ---- ListRepoSummaries ----

func TestGitHubController_ListRepoSummaries_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/github/repo/summaries", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newGitHubController(nil, nil).ListRepoSummaries, testsupport.NewCtx(req, rec), http.StatusUnauthorized)
}

func TestGitHubController_ListRepoSummaries_Success(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/github/repo/summaries", nil)
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()

	gh := &mocks.GitHubServiceMock{}
	gh.On("ListRepoSummaries", tmock.Anything, uint(1)).Return([]models.GitHubRepoSummary{{UserID: 1}}, nil)
	testsupport.AssertStatus(t, newGitHubController(gh, nil).ListRepoSummaries, testsupport.NewCtx(req, rec), http.StatusOK)
	gh.AssertExpectations(t)
}

// ---- SummarizeRepo ----

func TestGitHubController_SummarizeRepo_Unauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/github/repo/summarize", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newGitHubController(nil, nil).SummarizeRepo, testsupport.NewCtx(req, rec), http.StatusUnauthorized)
}

func TestGitHubController_SummarizeRepo_MissingFullName(t *testing.T) {
	body, _ := json.Marshal(map[string]string{"full_name": ""})
	req := httptest.NewRequest(http.MethodPost, "/api/github/repo/summarize", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newGitHubController(nil, nil).SummarizeRepo, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestGitHubController_SummarizeRepo_Success(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"full_name": "owner/repo", "force_refresh": false})
	req := httptest.NewRequest(http.MethodPost, "/api/github/repo/summarize", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()

	gh := &mocks.GitHubServiceMock{}
	gh.On("SummarizeRepo", tmock.Anything, uint(1), "owner/repo", false, "").
		Return(&models.GitHubRepoSummary{FullName: "owner/repo"}, nil)
	testsupport.AssertStatus(t, newGitHubController(gh, nil).SummarizeRepo, testsupport.NewCtx(req, rec), http.StatusOK)
	gh.AssertExpectations(t)
}

// #2176: 形が正しくない full_name は、本物のサービスの入口の検証で弾かれて 400 になる。
// サービスの依存（DB・トークン・OpenAI）を nil で作っているので、検証より先へ進めば panic で落ちる
// ＝ GitHub API へのリクエストまで届かない。
func TestGitHubController_SummarizeRepo_InvalidFullName(t *testing.T) {
	cases := []string{
		"../users/x",
		"owner/repo/../../x",
		"owner/repo?x=1",
		"owner/repo#x",
		"ownerrepo",
		"owner/repo/x",
		"owner/..",
		"owner/.",
		strings.Repeat("a", 40) + "/repo",
		"owner/" + strings.Repeat("r", 101),
	}
	// サービスはモック（期待なし）。ハンドラが入口で弾かずにサービスを呼ぶと、モックが失敗する
	gh := &mocks.GitHubServiceMock{}
	ctrl := newGitHubController(gh, nil)
	for _, fullName := range cases {
		t.Run(fullName, func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{"full_name": fullName})
			req := httptest.NewRequest(http.MethodPost, "/api/github/repo/summarize", bytes.NewBuffer(body))
			req.Header.Set("Content-Type", "application/json")
			req = testsupport.WithUserID(req, 1)
			rec := httptest.NewRecorder()
			testsupport.AssertStatus(t, ctrl.SummarizeRepo, testsupport.NewCtx(req, rec), http.StatusBadRequest)
		})
	}
	gh.AssertNotCalled(t, "SummarizeRepo", tmock.Anything, tmock.Anything, tmock.Anything, tmock.Anything, tmock.Anything)
}

// サービスが ErrInvalidRepoFullName を包んで返しても 400 にする（500 にしない）。
func TestGitHubController_SummarizeRepo_InvalidFullNameFromService(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"full_name": "owner/repo"})
	req := httptest.NewRequest(http.MethodPost, "/api/github/repo/summarize", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()

	gh := &mocks.GitHubServiceMock{}
	gh.On("SummarizeRepo", tmock.Anything, uint(1), "owner/repo", false, "").
		Return(nil, fmt.Errorf("wrap: %w", githubservice.ErrInvalidRepoFullName))
	testsupport.AssertStatus(t, newGitHubController(gh, nil).SummarizeRepo, testsupport.NewCtx(req, rec), http.StatusBadRequest)
	gh.AssertExpectations(t)
}

// サービスのエラーごとの HTTP ステータスと、利用者向けの文言を固定する（#2228・#2231 のレビュー）。
//   - 不正な出力は上流（AI）の応答の問題なので 500 ではなく 502 にし、作り直せる旨の文言を返す
//   - 再連携・権限の付与で直るもの（401・レート制限以外の 403）は 403 にし、サービスの文言をそのまま返す
//   - それ以外は従来どおり 500 で、内部の文言は返さない
//
// 本番と同じエラーハンドラー（middleware.CustomHTTPErrorHandler）を設定した Echo を通して、
// 応答の形（{error, code}）とステータスを確かめる（#2266 のレビュー）。testsupport.AssertStatus は
// Echo の既定のハンドラーを使うので、本番のハンドラーが APIError を扱えなくなっても気づけない。
func TestGitHubController_SummarizeRepo_ErrorStatus(t *testing.T) {
	cases := []struct {
		name        string
		err         error
		wantStatus  int
		wantMessage string
		wantCode    string
	}{
		{
			name:        "不正な出力は 502",
			err:         fmt.Errorf("AI summary generation failed: %w", fmt.Errorf("%w: summary_text が空です", githubservice.ErrInvalidRepoSummaryOutput)),
			wantStatus:  http.StatusBadGateway,
			wantMessage: "AIの要約をうまく作れませんでした",
			wantCode:    "BAD_GATEWAY",
		},
		{
			name:        "権限不足の 403 は再連携を促す 403",
			err:         &githubservice.GitHubReauthRequiredError{Reason: "このリポジトリを読む権限がありません。"},
			wantStatus:  http.StatusForbidden,
			wantMessage: "このリポジトリを読む権限がありません。",
		},
		{
			name:        "本人のリポジトリでない・未同期は 404 で同期を促す",
			err:         githubservice.ErrRepoNotSummarizable,
			wantStatus:  http.StatusNotFound,
			wantMessage: "リポジトリを同期してください",
		},
		{
			name:        "README の取得失敗は 500",
			err:         fmt.Errorf("failed to fetch README: %w", &githubservice.GitHubAPIError{StatusCode: http.StatusInternalServerError}),
			wantStatus:  http.StatusInternalServerError,
			wantMessage: "内部エラーが発生しました",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{"full_name": "owner/repo"})
			req := httptest.NewRequest(http.MethodPost, "/api/github/repo/summarize", bytes.NewBuffer(body))
			req.Header.Set("Content-Type", "application/json")
			req = testsupport.WithUserID(req, 1)
			rec := httptest.NewRecorder()

			gh := &mocks.GitHubServiceMock{}
			gh.On("SummarizeRepo", tmock.Anything, uint(1), "owner/repo", false, "").Return(nil, tc.err)
			e := echo.New()
			e.HTTPErrorHandler = middleware.CustomHTTPErrorHandler
			e.POST("/api/github/repo/summarize", newGitHubController(gh, nil).SummarizeRepo)
			e.ServeHTTP(rec, req)

			assert.Equal(t, tc.wantStatus, rec.Code)
			var resp struct {
				Error string `json:"error"`
				Code  string `json:"code"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("本番のエラー応答の形（JSON）になっていない: %q", rec.Body.String())
			}
			assert.Contains(t, resp.Error, tc.wantMessage)
			assert.NotEmpty(t, resp.Code)
			if tc.wantCode != "" {
				assert.Equal(t, tc.wantCode, resp.Code)
			}
			// 内部のエラーの文言（英語のセンチネルや GitHub のステータス）は利用者に返さない
			assert.NotContains(t, rec.Body.String(), "github api error")
			assert.NotContains(t, rec.Body.String(), "summary_text が空です")
			gh.AssertExpectations(t)
		})
	}
}

// ========== OAuthController ==========

func newOAuthController(svc *mocks.OAuthServiceMock) *authcontrollers.OAuthController {
	return authcontrollers.NewOAuthController(svc, nil, authsvc.NewOAuthCodeStore(nil))
}

// ---- GoogleLogin ----

func TestOAuthController_GoogleLogin_Success(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/auth/google", nil)
	rec := httptest.NewRecorder()

	svc := &mocks.OAuthServiceMock{}
	svc.On("GetGoogleAuthURL", tmock.AnythingOfType("string")).Return("https://accounts.google.com/auth?state=xxx")
	testsupport.AssertStatus(t, newOAuthController(svc).GoogleLogin, testsupport.NewCtx(req, rec), http.StatusTemporaryRedirect)
	assert.Contains(t, rec.Header().Get("Location"), "accounts.google.com")
}

// ---- GitHubLogin ----

func TestOAuthController_GitHubLogin_Success(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/auth/github", nil)
	rec := httptest.NewRecorder()

	svc := &mocks.OAuthServiceMock{}
	svc.On("GetGitHubAuthURL", tmock.AnythingOfType("string")).Return("https://github.com/login/oauth/authorize?state=xxx")
	testsupport.AssertStatus(t, newOAuthController(svc).GitHubLogin, testsupport.NewCtx(req, rec), http.StatusTemporaryRedirect)
	assert.Contains(t, rec.Header().Get("Location"), "github.com")
}

// ---- GoogleCallback ----

func TestOAuthController_GoogleCallback_MissingCode(t *testing.T) {
	// state検証をスキップするためcookieなしリクエスト → stateミスマッチでリダイレクト(307)
	req := httptest.NewRequest(http.MethodGet, "/api/auth/google/callback", nil)
	rec := httptest.NewRecorder()
	// VerifyOAuthState は cookie がないため false を返す → Redirect 307
	testsupport.AssertStatus(t, newOAuthController(nil).GoogleCallback, testsupport.NewCtx(req, rec), http.StatusTemporaryRedirect)
}

func TestOAuthController_GitHubCallback_MissingCode(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/auth/github/callback", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newOAuthController(nil).GitHubCallback, testsupport.NewCtx(req, rec), http.StatusTemporaryRedirect)
}

// ========== RealtimeController ==========

func newRealtimeController(interviewSvc *mocks.InterviewServiceMock, realtimeSvc *mocks.RealtimeUsageServiceMock) *interviewcontrollers.RealtimeController {
	return interviewcontrollers.NewRealtimeController(interviewSvc, realtimeSvc)
}

// ---- Token ----

func TestRealtimeController_Token_MissingFields(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"user_id": 0, "interview_id": 0})
	req := httptest.NewRequest(http.MethodPost, "/api/realtime/token", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newRealtimeController(nil, nil).Token, testsupport.NewCtx(req, rec), http.StatusBadRequest)
}

func TestRealtimeController_Token_Forbidden(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"user_id": 1, "interview_id": 2})
	req := httptest.NewRequest(http.MethodPost, "/api/realtime/token", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()

	svc := &mocks.InterviewServiceMock{}
	svc.On("CreateRealtimeToken", tmock.Anything, uint(1), uint(2)).Return("", shared.ErrForbidden)
	testsupport.AssertStatus(t, newRealtimeController(svc, nil).Token, testsupport.NewCtx(req, rec), http.StatusForbidden)
}

func TestRealtimeController_Token_Success(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"user_id": 1, "interview_id": 2})
	req := httptest.NewRequest(http.MethodPost, "/api/realtime/token", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()

	svc := &mocks.InterviewServiceMock{}
	svc.On("CreateRealtimeToken", tmock.Anything, uint(1), uint(2)).Return("ephemeral-secret-token", nil)
	testsupport.AssertStatus(t, newRealtimeController(svc, nil).Token, testsupport.NewCtx(req, rec), http.StatusOK)

	var resp map[string]string
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.Equal(t, "ephemeral-secret-token", resp["client_secret"])
	svc.AssertExpectations(t)
}

func TestRealtimeController_Token_TooManyRequests(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"user_id": 1, "interview_id": 2})
	req := httptest.NewRequest(http.MethodPost, "/api/realtime/token", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	rec := httptest.NewRecorder()

	svc := &mocks.InterviewServiceMock{}
	svc.On("CreateRealtimeToken", tmock.Anything, uint(1), uint(2)).Return("", fmt.Errorf("%w: max 10 concurrent sessions", interviewsvc.ErrRealtimeCapacityExceeded))
	testsupport.AssertStatus(t, newRealtimeController(svc, nil).Token, testsupport.NewCtx(req, rec), http.StatusTooManyRequests)
}

// TestRealtimeController_Token_IgnoresBodyUserID は、他人のIDを本文で指定しても
// 認証済みユーザーとしてしか ephemeral key を発行できないことを検証する。
//
// CreateRealtimeToken 内の isAllowed は actorID == ownerID で通るため、
// 本文の user_id を信頼すると、被害者のIDとセッションIDを両方指定するだけで
// 他人の面接セッションのキーを発行できてしまう(IDOR)。
func TestRealtimeController_Token_IgnoresBodyUserID(t *testing.T) {
	// 攻撃者(7)が被害者(1)になりすまそうとする。
	body, _ := json.Marshal(map[string]any{"user_id": 1, "interview_id": 2})
	req := httptest.NewRequest(http.MethodPost, "/api/realtime/token", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 7)
	rec := httptest.NewRecorder()

	svc := &mocks.InterviewServiceMock{}
	testsupport.AssertStatus(t, newRealtimeController(svc, nil).Token, testsupport.NewCtx(req, rec), http.StatusForbidden)
	// 被害者IDでサービスが呼ばれていないこと。
	svc.AssertNotCalled(t, "CreateRealtimeToken", tmock.Anything, uint(1), uint(2))
}

// user_id 未指定でも認証済みIDで発行できる（本文の user_id は不要になった）。
func TestRealtimeController_Token_UsesAuthenticatedIDWithoutBodyUserID(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"interview_id": 2})
	req := httptest.NewRequest(http.MethodPost, "/api/realtime/token", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 7)
	rec := httptest.NewRecorder()

	svc := &mocks.InterviewServiceMock{}
	svc.On("CreateRealtimeToken", tmock.Anything, uint(7), uint(2)).Return("secret", nil)
	testsupport.AssertStatus(t, newRealtimeController(svc, nil).Token, testsupport.NewCtx(req, rec), http.StatusOK)
	svc.AssertCalled(t, "CreateRealtimeToken", tmock.Anything, uint(7), uint(2))
}

func TestRealtimeController_Token_Unauthorized(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"interview_id": 2})
	req := httptest.NewRequest(http.MethodPost, "/api/realtime/token", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	svc := &mocks.InterviewServiceMock{}
	testsupport.AssertStatus(t, newRealtimeController(svc, nil).Token, testsupport.NewCtx(req, rec), http.StatusUnauthorized)
	svc.AssertNotCalled(t, "CreateRealtimeToken")
}

// ---- SessionInfo ----

func TestRealtimeController_SessionInfo_WithService(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/realtime/session-info", nil)
	rec := httptest.NewRecorder()

	rtSvc := &mocks.RealtimeUsageServiceMock{}
	rtSvc.On("SessionDurationMinutes").Return(15)
	testsupport.AssertStatus(t, newRealtimeController(nil, rtSvc).SessionInfo, testsupport.NewCtx(req, rec), http.StatusOK)

	var resp map[string]any
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.Equal(t, float64(15), resp["session_minutes"])
	assert.Equal(t, false, resp["realtime_experiment"])
	rtSvc.AssertExpectations(t)
}

func TestRealtimeController_SessionInfo_NilService(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/realtime/session-info", nil)
	rec := httptest.NewRecorder()
	// nil インターフェースを直接渡すとデフォルト10分が返る
	ctrl := interviewcontrollers.NewRealtimeController(nil, nil)
	testsupport.AssertStatus(t, ctrl.SessionInfo, testsupport.NewCtx(req, rec), http.StatusOK)

	var resp map[string]any
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.Equal(t, float64(10), resp["session_minutes"])
}

// ========== IntegratedProfileController ==========

func newIntegratedProfileController(
	cf *mocks.CrossFeatureServiceMock,
	sc *mocks.InterviewSessionCounterMock,
	rd *mocks.ResumeDocumentFinderMock,
) *usercontrollers.IntegratedProfileController {
	return usercontrollers.NewIntegratedProfileController(cf, sc, rd)
}

// user_idは認証済みユーザーID(EchoUserAuth経由のリクエストコンテキスト)から取得する。
// 以前はクエリのuser_idを未検証で信頼しており、認証なしで任意ユーザーの
// プロファイルを取得できた。

func TestIntegratedProfileController_GetProfile_Unauthenticated(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/user/profile?user_id=1&session_id=sess-1", nil)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newIntegratedProfileController(nil, nil, nil).GetProfile, testsupport.NewCtx(req, rec), http.StatusUnauthorized)
}

// session_id 省略時は書き込み先（ResolveDiagnosisSessionID）のスコアを返す（SOCAIAGENT-744）。
func TestIntegratedProfileController_GetProfile_WithoutSessionID(t *testing.T) {
	tests := []struct {
		name       string
		resolved   string
		resolveErr error
		wantStatus int
	}{
		{name: "チャット診断あり", resolved: "sess-diag", wantStatus: http.StatusOK},
		{name: "チャット診断なしは面接スナップショット", resolved: "interview-1", wantStatus: http.StatusOK},
		{name: "解決に失敗したら500", resolveErr: errors.New("db down"), wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/user/profile", nil), 1)
			rec := httptest.NewRecorder()
			cf := &mocks.CrossFeatureServiceMock{}
			sc := &mocks.InterviewSessionCounterMock{}
			rd := &mocks.ResumeDocumentFinderMock{}
			cf.On("ResolveDiagnosisSessionID", uint(1)).Return(tt.resolved, tt.resolveErr)
			if tt.resolveErr == nil {
				sc.On("CountByUser", uint(1)).Return(int64(0), nil)
				rd.On("FindDocumentsByUserID", uint(1)).Return([]models.ResumeDocument{}, nil)
				cf.On("BuildIntegratedProfile", uint(1), tt.resolved, 0, false).
					Return(&flywheel.UserIntegratedProfile{UserID: 1, ChatSessionID: tt.resolved}, nil)
			}

			testsupport.AssertStatus(t, newIntegratedProfileController(cf, sc, rd).GetProfile, testsupport.NewCtx(req, rec), tt.wantStatus)
			cf.AssertExpectations(t)
			if tt.resolveErr == nil {
				var body map[string]any
				assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
				assert.Equal(t, tt.resolved, body["chat_session_id"])
			}
		})
	}
}

func TestIntegratedProfileController_GetProfile_Success(t *testing.T) {
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/user/profile?session_id=sess-abc", nil), 1)
	rec := httptest.NewRecorder()

	cf := &mocks.CrossFeatureServiceMock{}
	sc := &mocks.InterviewSessionCounterMock{}
	rd := &mocks.ResumeDocumentFinderMock{}

	sc.On("CountByUser", uint(1)).Return(int64(3), nil)
	rd.On("FindDocumentsByUserID", uint(1)).Return([]models.ResumeDocument{{Status: "reviewed"}}, nil)
	cf.On("BuildIntegratedProfile", uint(1), "sess-abc", 3, true).Return(&flywheel.UserIntegratedProfile{UserID: 1}, nil)

	testsupport.AssertStatus(t, newIntegratedProfileController(cf, sc, rd).GetProfile, testsupport.NewCtx(req, rec), http.StatusOK)

	var body map[string]any
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	cf.AssertExpectations(t)
	sc.AssertExpectations(t)
	rd.AssertExpectations(t)
}

// クエリのuser_idは無視され、認証済みユーザーIDが使われること。
func TestIntegratedProfileController_GetProfile_IgnoresQueryUserID(t *testing.T) {
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/user/profile?user_id=999&session_id=sess-abc", nil), 1)
	rec := httptest.NewRecorder()

	cf := &mocks.CrossFeatureServiceMock{}
	sc := &mocks.InterviewSessionCounterMock{}
	rd := &mocks.ResumeDocumentFinderMock{}

	sc.On("CountByUser", uint(1)).Return(int64(0), nil)
	rd.On("FindDocumentsByUserID", uint(1)).Return([]models.ResumeDocument{}, nil)
	cf.On("BuildIntegratedProfile", uint(1), "sess-abc", 0, false).Return(&flywheel.UserIntegratedProfile{UserID: 1}, nil)

	testsupport.AssertStatus(t, newIntegratedProfileController(cf, sc, rd).GetProfile, testsupport.NewCtx(req, rec), http.StatusOK)
	cf.AssertExpectations(t)
}

func TestIntegratedProfileController_GetProfile_ServiceError(t *testing.T) {
	req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/user/profile?session_id=sess-abc", nil), 1)
	rec := httptest.NewRecorder()

	cf := &mocks.CrossFeatureServiceMock{}
	sc := &mocks.InterviewSessionCounterMock{}
	rd := &mocks.ResumeDocumentFinderMock{}

	sc.On("CountByUser", uint(1)).Return(int64(0), nil)
	rd.On("FindDocumentsByUserID", uint(1)).Return([]models.ResumeDocument{}, nil)
	cf.On("BuildIntegratedProfile", uint(1), "sess-abc", 0, false).Return(nil, errors.New("service failure"))

	testsupport.AssertStatus(t, newIntegratedProfileController(cf, sc, rd).GetProfile, testsupport.NewCtx(req, rec), http.StatusInternalServerError)
}

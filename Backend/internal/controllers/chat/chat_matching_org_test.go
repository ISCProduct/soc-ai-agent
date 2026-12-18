package chat_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/middleware"
	"Backend/internal/services/chat"
	"Backend/internal/services/shared"

	"github.com/stretchr/testify/mock"
)

type orgRecordingJobs struct {
	shared.JobEnqueuer
	userID, orgID uint
	sessionID     string
	calls         int
}

func (j *orgRecordingJobs) EnqueueChatMatchingRecalc(userID, orgID uint, sessionID string) error {
	j.calls++
	j.userID, j.orgID, j.sessionID = userID, orgID, sessionID
	return nil
}

// チャットの後の再マッチングは、認証情報の組織 ID で投入する（面接の再マッチングと同じ。SOCAIAGENT-954）。
func TestChatController_Chat_EnqueuesMatchingWithAuthOrganization(t *testing.T) {
	chatSvc := &mocks.ChatServiceMock{}
	chatSvc.On("ClaimSessionOwnership", "s2", uint(1)).Return(nil)
	chatSvc.On("SessionHasOtherUserMessages", "s2", uint(1)).Return(false, nil)
	chatSvc.On("ProcessChat", mock.Anything, mock.Anything).Return(&chat.ChatResponse{Response: "ok"}, nil)
	jobs := &orgRecordingJobs{}
	c := newChatController(chatSvc, nil, nil, nil, nil)
	c.SetJobEnqueuer(jobs)

	req := httptest.NewRequest(http.MethodPost, "/api/chat", bytes.NewBufferString(`{"session_id":"s2","message":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	req = testsupport.WithUserID(req, 1)
	req = req.WithContext(context.WithValue(req.Context(), middleware.OrganizationIDContextKey, uint(42)))
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, c.Chat, testsupport.NewCtx(req, rec), http.StatusOK)

	if jobs.calls != 1 || jobs.userID != 1 || jobs.orgID != 42 || jobs.sessionID != "s2" {
		t.Fatalf("投入 = calls=%d user=%d org=%d session=%q, want 1回 user=1 org=42 session=s2", jobs.calls, jobs.userID, jobs.orgID, jobs.sessionID)
	}
}

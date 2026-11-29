package admin_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	admincontroller "Backend/internal/controllers/admin"
	adminservice "Backend/internal/services/admin"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

type failedResearchResetter struct{}

func (failedResearchResetter) ResetIndexed(context.Context) (int64, error) {
	return 0, errors.New("database unavailable")
}

func TestReindexCompanyResearchExplainsRecoveryAfterPartialReset(t *testing.T) {
	rag := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer rag.Close()

	t.Setenv("RAG_REVIEW_URL", rag.URL)
	svc := adminservice.NewAdminVectorService()
	svc.SetCompanyResearchRepository(failedResearchResetter{})
	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/api/admin/vector/company-research/reindex", nil)
	ctx := e.NewContext(req, httptest.NewRecorder())
	err := admincontroller.NewAdminVectorController(svc).ReindexCompanyResearch(ctx)
	require.Error(t, err)
	httpErr, ok := err.(*echo.HTTPError)
	require.True(t, ok)
	require.Equal(t, http.StatusInternalServerError, httpErr.Code)
	require.Contains(t, httpErr.Message.(string), "このAPIを再実行")
	require.NotContains(t, httpErr.Message.(string), "database unavailable")
	require.NotNil(t, httpErr.Internal)
}

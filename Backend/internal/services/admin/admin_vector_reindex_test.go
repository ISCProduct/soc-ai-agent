package admin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

type fakeCompanyResearchResetter struct {
	count int64
	err   error
}

func (f fakeCompanyResearchResetter) ResetIndexed(context.Context) (int64, error) {
	return f.count, f.err
}

func TestQueueCompanyResearchReindexReturnsQueuedCount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/company-research/reset" {
			http.Error(w, "unexpected path", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	svc := &AdminVectorService{ragBaseURL: server.URL, httpClient: server.Client()}
	svc.SetCompanyResearchRepository(fakeCompanyResearchResetter{count: 12})
	result, err := svc.QueueCompanyResearchReindex(context.Background())
	require.NoError(t, err)
	require.Equal(t, 202, result.StatusCode)
	require.Equal(t, int64(12), result.Payload.(map[string]any)["queued_documents"])
}

func TestQueueCompanyResearchReindexPropagatesRepositoryError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer server.Close()
	svc := &AdminVectorService{ragBaseURL: server.URL, httpClient: server.Client()}
	svc.SetCompanyResearchRepository(fakeCompanyResearchResetter{err: errors.New("db unavailable")})
	_, err := svc.QueueCompanyResearchReindex(context.Background())
	require.Error(t, err)
	require.ErrorIs(t, err, ErrCompanyResearchReindexQueue)
}

// リセット要求の送信後に応答が切れたら、結果不明として区別できるエラーを返す。
func TestQueueCompanyResearchReindexMarksUnknownResetResult(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		require.NoError(t, err)
		_ = conn.Close()
	}))
	defer server.Close()
	svc := &AdminVectorService{ragBaseURL: server.URL, httpClient: server.Client()}
	svc.SetCompanyResearchRepository(fakeCompanyResearchResetter{count: 1})
	_, err := svc.QueueCompanyResearchReindex(context.Background())
	require.ErrorIs(t, err, ErrCompanyResearchResetUnknown)
}

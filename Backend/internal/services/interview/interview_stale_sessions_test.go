package interview

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"Backend/internal/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// staleRepoStub は期限切れ面接の検索と条件付き終了を足した sessionRepoStub（SOCAIAGENT-1061）。
// MarkFinishedIfInProgress は本物と同じく「in_progress の行だけ」を更新し、勝ったかを返す。
type staleRepoStub struct {
	*sessionRepoStub
	mu            sync.Mutex
	listErr       error
	markErr       error
	gotBefore     time.Time
	gotLimit      int
	markSucceeded int
}

func (r *staleRepoStub) ListStaleInProgress(_ context.Context, startedBefore time.Time, limit int) ([]models.InterviewSession, error) {
	r.gotBefore, r.gotLimit = startedBefore, limit
	if r.listErr != nil {
		return nil, r.listErr
	}
	var out []models.InterviewSession
	for _, s := range r.sessions {
		if s.Status == "in_progress" && s.StartedAt != nil && s.StartedAt.Before(startedBefore) {
			out = append(out, *s)
		}
	}
	return out, nil
}

func (r *staleRepoStub) MarkFinishedIfInProgress(_ context.Context, id uint, endedAt time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.markErr != nil {
		return false, r.markErr
	}
	s, ok := r.sessions[id]
	if !ok || s.Status != "in_progress" {
		return false, nil
	}
	s.Status = "finished"
	s.EndedAt = &endedAt
	r.markSucceeded++
	return true, nil
}

// Update は条件付き終了の後の費用の書き込み。並行テストで map を守る。
func (r *staleRepoStub) Update(session *models.InterviewSession) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sessionRepoStub.Update(session)
}

func TestCloseStaleSessions(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { t := now.Add(-d); return &t }
	oneUtterance := []models.InterviewUtterance{{SessionID: 1, Role: "user", Text: "回答"}}

	tests := []struct {
		name         string
		session      *models.InterviewSession
		utterances   []models.InterviewUtterance
		utterErr     error
		wantClosed   int
		wantEnqueued int
		wantStatus   string
	}{
		{
			name:         "既定の閾値(45+15=60分)より前に始まった進行中は閉じ、発話があればレポートを投入する",
			session:      &models.InterviewSession{ID: 1, UserID: 10, Status: "in_progress", StartedAt: ago(61 * time.Minute)},
			utterances:   oneUtterance,
			wantClosed:   1,
			wantEnqueued: 1,
			wantStatus:   "finished",
		},
		{
			name:       "発話が0件なら閉じるだけでレポートは投入しない",
			session:    &models.InterviewSession{ID: 1, UserID: 10, Status: "in_progress", StartedAt: ago(90 * time.Minute)},
			wantClosed: 1,
			wantStatus: "finished",
		},
		{
			name:         "発話の取得に失敗したら、通常の終了と同じくレポートを投入する",
			session:      &models.InterviewSession{ID: 1, UserID: 10, Status: "in_progress", StartedAt: ago(90 * time.Minute)},
			utterErr:     errors.New("db down"),
			wantClosed:   1,
			wantEnqueued: 1,
			wantStatus:   "finished",
		},
		{
			name:       "閾値より新しい進行中には何もしない",
			session:    &models.InterviewSession{ID: 1, UserID: 10, Status: "in_progress", StartedAt: ago(59 * time.Minute)},
			utterances: oneUtterance,
			wantStatus: "in_progress",
		},
		{
			name:       "既に終了済みには何もしない",
			session:    &models.InterviewSession{ID: 1, UserID: 10, Status: "finished", StartedAt: ago(90 * time.Minute)},
			utterances: oneUtterance,
			wantStatus: "finished",
		},
		{
			name:       "開始が24時間より前なら閉じるだけでレポートは投入しない（初回の一括投入を防ぐ）",
			session:    &models.InterviewSession{ID: 1, UserID: 10, Status: "in_progress", StartedAt: ago(25 * time.Hour)},
			utterances: oneUtterance,
			wantClosed: 1,
			wantStatus: "finished",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &staleRepoStub{sessionRepoStub: newSessionRepoStub(tt.session)}
			svc := NewInterviewService(repo, &utterRepoStub{utterances: tt.utterances, findErr: tt.utterErr}, nil, nil, nil, nil, nil)
			jobs := &stubJobEnqueuer{}
			svc.SetJobEnqueuer(jobs)
			gate := NewCapacityGate(nil, 10, time.Hour)
			svc.SetCapacityGate(gate)
			if tt.session.Status == "in_progress" {
				require.NoError(t, gate.Acquire(context.Background(), tt.session.ID, 0))
			}

			closed, enqueued, err := svc.CloseStaleSessions(context.Background(), now)

			require.NoError(t, err)
			assert.Equal(t, tt.wantClosed, closed)
			assert.Equal(t, tt.wantEnqueued, enqueued)
			assert.Equal(t, tt.wantEnqueued, jobs.reportCalls)
			assert.Equal(t, tt.wantStatus, repo.sessions[1].Status)
			active, _ := gate.Active(context.Background())
			if tt.wantClosed == 1 {
				assert.Equal(t, int64(0), active, "閉じたら枠を返す")
				require.NotNil(t, repo.sessions[1].EndedAt)
				assert.Equal(t, now, *repo.sessions[1].EndedAt)
				assert.Greater(t, repo.sessions[1].EstimatedCostUSD, 0.0, "費用推定を設定する")
			} else if tt.session.Status == "in_progress" {
				assert.Equal(t, int64(1), active, "閉じないなら枠はそのまま")
			}
			assert.Equal(t, 100, repo.gotLimit, "1回あたり上限100件")
			assert.Equal(t, now.Add(-60*time.Minute), repo.gotBefore)
		})
	}
}

func TestCloseStaleSessions_ThresholdFromEnv(t *testing.T) {
	t.Setenv("INTERVIEW_TURN_MAX_MINUTES", "30")
	t.Setenv("INTERVIEW_STALE_SESSION_GRACE_MINUTES", "5")
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	repo := &staleRepoStub{sessionRepoStub: newSessionRepoStub()}
	svc := NewInterviewService(repo, &utterRepoStub{}, nil, nil, nil, nil, nil)

	_, _, err := svc.CloseStaleSessions(context.Background(), now)

	require.NoError(t, err)
	assert.Equal(t, now.Add(-35*time.Minute), repo.gotBefore)
}

// 複数タスクが同じ期限切れ面接を同時に閉じようとしても、条件付き更新に勝った1つだけが投入する。
func TestCloseStaleSessions_ConcurrentSweepsEnqueueOnce(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	started := now.Add(-2 * time.Hour)
	repo := &staleRepoStub{sessionRepoStub: newSessionRepoStub(&models.InterviewSession{ID: 1, UserID: 10, Status: "in_progress", StartedAt: &started})}
	utter := &utterRepoStub{utterances: []models.InterviewUtterance{{SessionID: 1, Role: "user", Text: "回答"}}}
	jobsA, jobsB := &stubJobEnqueuer{}, &stubJobEnqueuer{}
	svcA := NewInterviewService(repo, utter, nil, nil, nil, nil, nil)
	svcA.SetJobEnqueuer(jobsA)
	svcB := NewInterviewService(repo, utter, nil, nil, nil, nil, nil)
	svcB.SetJobEnqueuer(jobsB)

	// 両タスクとも検索では同じ行を見つけた状態から、条件付き更新を競わせる
	listed, err := repo.ListStaleInProgress(context.Background(), now.Add(-time.Hour), 100)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	var wg sync.WaitGroup
	for _, svc := range []*InterviewService{svcA, svcB} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			svc.closeStaleSession(context.Background(), repo, listed[0], now)
		}()
	}
	wg.Wait()

	assert.Equal(t, 1, repo.markSucceeded)
	assert.Equal(t, 1, jobsA.reportCalls+jobsB.reportCalls)
}

func TestCloseStaleSessions_Errors(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	started := now.Add(-2 * time.Hour)

	t.Run("検索の失敗はそのまま返す", func(t *testing.T) {
		repo := &staleRepoStub{sessionRepoStub: newSessionRepoStub(), listErr: errors.New("db down")}
		svc := NewInterviewService(repo, &utterRepoStub{}, nil, nil, nil, nil, nil)
		_, _, err := svc.CloseStaleSessions(context.Background(), now)
		assert.Error(t, err)
	})

	t.Run("条件付き更新の失敗は数えず投入もしない", func(t *testing.T) {
		repo := &staleRepoStub{
			sessionRepoStub: newSessionRepoStub(&models.InterviewSession{ID: 1, UserID: 10, Status: "in_progress", StartedAt: &started}),
			markErr:         errors.New("db down"),
		}
		svc := NewInterviewService(repo, &utterRepoStub{utterances: []models.InterviewUtterance{{SessionID: 1}}}, nil, nil, nil, nil, nil)
		jobs := &stubJobEnqueuer{}
		svc.SetJobEnqueuer(jobs)
		closed, enqueued, err := svc.CloseStaleSessions(context.Background(), now)
		require.NoError(t, err)
		assert.Equal(t, 0, closed)
		assert.Equal(t, 0, enqueued)
		assert.Equal(t, 0, jobs.reportCalls)
	})

	t.Run("期限切れの検索に対応しないリポジトリならエラー", func(t *testing.T) {
		svc := NewInterviewService(newSessionRepoStub(), &utterRepoStub{}, nil, nil, nil, nil, nil)
		_, _, err := svc.CloseStaleSessions(context.Background(), now)
		assert.Error(t, err)
	})
}

func TestStaleSessionSweepEnabled(t *testing.T) {
	tests := []struct {
		value string
		want  bool
	}{
		{"", true},
		{"on", true},
		{"off", false},
		{" OFF ", false},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			t.Setenv("INTERVIEW_STALE_SESSION_SWEEP", tt.value)
			assert.Equal(t, tt.want, StaleSessionSweepEnabled())
		})
	}
}

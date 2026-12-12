package resume

import (
	"errors"
	"testing"
	"time"

	"Backend/internal/services/shared"
)

type recalcEnqueuer struct {
	shared.JobEnqueuer
	err           error
	calls         int
	userID, orgID uint
	sessionID     string
}

func (e *recalcEnqueuer) EnqueueMatchingRecalc(userID, orgID uint, sessionID string) error {
	e.calls++
	e.userID, e.orgID, e.sessionID = userID, orgID, sessionID
	return e.err
}

// キューに入れられたら直接実行しない。入れられなければ従来どおり直接実行する。
func TestRequestRematchQueueOrFallback(t *testing.T) {
	tests := []struct {
		name       string
		jobs       *recalcEnqueuer
		wantDirect bool
	}{
		{"キュー成功", &recalcEnqueuer{}, false},
		{"キュー失敗はフォールバック", &recalcEnqueuer{err: errors.New("redis down")}, true},
		{"キュー未設定はフォールバック", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			matcher := &stubMatchingRunner{done: make(chan struct{})}
			s := &ResumeService{matchingRunner: matcher}
			if tt.jobs != nil {
				s.jobs = tt.jobs
			}
			s.requestRematch(8, 3, "chat-9")

			if tt.wantDirect {
				select {
				case <-matcher.done:
				case <-time.After(2 * time.Second):
					t.Fatal("直接実行されなかった")
				}
			} else {
				time.Sleep(100 * time.Millisecond)
				matcher.mu.Lock()
				calls := matcher.calls
				matcher.mu.Unlock()
				if calls != 0 {
					t.Fatalf("キュー成功なのに直接実行された calls=%d", calls)
				}
			}
			if tt.jobs != nil && (tt.jobs.calls != 1 || tt.jobs.userID != 8 || tt.jobs.orgID != 3 || tt.jobs.sessionID != "chat-9") {
				t.Fatalf("enqueue=%+v", tt.jobs)
			}
		})
	}
}

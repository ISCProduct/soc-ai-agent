package chat

import (
	"errors"
	"sync"
	"testing"
	"time"

	"Backend/internal/services/shared"
)

// chatRecalcJobs はチャット後の再マッチングの投入を記録する。
type chatRecalcJobs struct {
	shared.JobEnqueuer
	mu      sync.Mutex
	err     error
	calls   []recalcCall
	quality int
}

type recalcCall struct {
	userID, orgID uint
	sessionID     string
}

func (j *chatRecalcJobs) EnqueueChatMatchingRecalc(userID, orgID uint, sessionID string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.calls = append(j.calls, recalcCall{userID, orgID, sessionID})
	return j.err
}

func (j *chatRecalcJobs) EnqueueDiagnosisQuality(uint, string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.quality++
	return nil
}

func (j *chatRecalcJobs) recorded() ([]recalcCall, int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]recalcCall(nil), j.calls...), j.quality
}

// キューに入れられたら、このプロセスでは計算しない（タイマーも置かない）。SOCAIAGENT-954
func TestScheduleBackgroundMatching_EnqueuesToQueue(t *testing.T) {
	stub := &stubMatchingService{}
	jobs := &chatRecalcJobs{}
	c := &ChatController{matchingService: stub, jobs: jobs}

	c.scheduleBackgroundMatching(7, 3, "s1")

	calls, _ := jobs.recorded()
	if len(calls) != 1 || calls[0] != (recalcCall{7, 3, "s1"}) {
		t.Fatalf("投入 = %+v, want user=7 org=3 session=s1 の1回", calls)
	}
	if _, ok := c.matchingTimers.Load("s1"); ok {
		t.Fatal("キューに入れたのにタイマーも置いた（二重に計算する）")
	}
	time.Sleep(matchingDebounceDelay + 500*time.Millisecond)
	if n := stub.calls.Load(); n != 0 {
		t.Fatalf("キューに入れたのにこのプロセスでも %d 回計算した", n)
	}
}

// 投入に失敗したら、今のタイマー処理で計算し、品質評価もこれまでどおり投入する。
func TestScheduleBackgroundMatching_FallsBackToTimerWhenEnqueueFails(t *testing.T) {
	stub := &stubMatchingService{entered: make(chan struct{}, 1)}
	jobs := &chatRecalcJobs{err: errors.New("redis down")}
	c := &ChatController{matchingService: stub, jobs: jobs}

	c.scheduleBackgroundMatching(7, 3, "s1")

	if _, ok := c.matchingTimers.Load("s1"); !ok {
		t.Fatal("投入に失敗したのにタイマーを置いていない（計算されない）")
	}
	select {
	case <-stub.entered:
	case <-time.After(matchingDebounceDelay + 3*time.Second):
		t.Fatal("タイマーで計算されない")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, q := jobs.recorded(); q == 1 {
			break
		}
		if time.Now().After(deadline) {
			_, q := jobs.recorded()
			t.Fatalf("品質評価の投入 = %d, want 1", q)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

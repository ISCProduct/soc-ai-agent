package interview

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/services/costs"
	"Backend/internal/usagectx"
)

// budgetStub は予算の判定の結果を固定で返す。
type budgetStub struct {
	allowed bool
	userIDs []uint
}

func (b *budgetStub) Status(_ context.Context, userID uint) (costs.AIBudgetStatus, error) {
	b.userIDs = append(b.userIDs, userID)
	return costs.AIBudgetStatus{Allowed: b.allowed}, nil
}

// newReportTestService は、LLM の呼び出し回数を数える面接サービスを作る。
func newReportTestService(t *testing.T) (*InterviewService, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{}"}}]}`))
	}))
	t.Cleanup(srv.Close)
	svc := NewInterviewService(newSessionRepoStub(&models.InterviewSession{ID: 7, UserID: 3, Status: "finished", Language: "ja"}),
		&utterRepoStub{utterances: evidenceTestUtterances()}, &reportRepoStub{}, nil, nil, openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"), nil)
	return svc, &calls
}

// 面接レポートの生成は、レポートの持ち主の予算で判定し、超過なら LLM を呼ばない（SOCAIAGENT-656）。
func TestGenerateReport_BudgetCheck(t *testing.T) {
	tests := []struct {
		name      string
		allowed   bool
		wantErr   bool
		wantCalls bool
	}{
		{name: "予算の範囲内なら生成する", allowed: true, wantCalls: true},
		{name: "超過していれば LLM を呼ばずに止める", allowed: false, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, calls := newReportTestService(t)
			budget := &budgetStub{allowed: tt.allowed}
			svc.SetAIBudget(budget)

			err := svc.generateReport(context.Background(), 7)

			if tt.wantErr && !errors.Is(err, usagectx.ErrAIBudgetExceeded) {
				t.Fatalf("予算超過のエラーにならない: %v", err)
			}
			if got := calls.Load() > 0; got != tt.wantCalls {
				t.Fatalf("LLM の呼び出し有無 = %v, want %v（calls=%d）", got, tt.wantCalls, calls.Load())
			}
			// 他のユーザーの予算に計上しない: 判定の相手はセッションの持ち主（UserID=3）
			for _, id := range budget.userIDs {
				if id != 3 {
					t.Fatalf("予算の判定の相手が持ち主でない: %d", id)
				}
			}
			if len(budget.userIDs) == 0 {
				t.Fatal("予算の判定をしていない")
			}
		})
	}
}

// 面接レポート全体に締切がかかる。締切が短ければ、LLM を呼ぶ前に打ち切られる（SOCAIAGENT-656）。
func TestGenerateReport_HasOverallDeadline(t *testing.T) {
	t.Setenv("INTERVIEW_REPORT_TIMEOUT_SECONDS", "1")
	svc, calls := newReportTestService(t)

	started := time.Now()
	err := svc.generateReport(context.Background(), 7)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("締切で打ち切られない: %v", err)
	}
	// 残り時間が1回の試行に足りないので、送らずに止める（openai.llmMinAttemptRemaining）
	if calls.Load() != 0 {
		t.Fatalf("締切に間に合わない呼び出しを送った: %d", calls.Load())
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("打ち切りまでが長すぎる: %s", elapsed)
	}
}

// 停止の期限を過ぎたら、実行中のレポート生成の ctx を取り消す（SOCAIAGENT-656）。
func TestStopWorker_CancelsInFlightReportAtDeadline(t *testing.T) {
	svc := NewInterviewService(nil, nil, nil, nil, nil, nil, nil)
	started := make(chan struct{})
	canceled := make(chan struct{})
	svc.reportJob = func(ctx context.Context, _ uint) error {
		close(started)
		select {
		case <-ctx.Done():
			close(canceled)
		case <-time.After(5 * time.Second):
		}
		return ctx.Err()
	}
	svc.StartWorker()
	if !svc.offerReportJob(8) {
		t.Fatal("ジョブを投入できない")
	}
	<-started

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	svc.StopWorker(ctx)

	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("停止の期限を過ぎても、実行中のレポート生成が取り消されない")
	}
}

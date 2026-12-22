package queue_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"Backend/internal/queue"

	"github.com/hibiken/asynq"
)

// waitUntil は cond が true になるまで最大 d 待つ。
func waitUntil(d time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
	return true
}

// 再マッチングで枠が埋まっていても、確認メール（critical）と面接レポート（default）は待たされずに処理される（SOCAIAGENT-954）。
// 再マッチングは専用の matching キューで、メール・面接レポートとは別のワーカーの枠（2 件）で動く。
func TestMatchingRecalc_DoesNotBlockEmailAndReport(t *testing.T) {
	t.Setenv("TOKEN_ENCRYPTION_KEY", "test-sealing-key") // 学生向けメールのジョブは暗号鍵が無いと投入しない（SOCAIAGENT-969）
	rdb := newMiniRedis(t)
	client := queue.NewClient(rdb)
	defer client.Close()
	insp := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	defer insp.Close()

	release := make(chan struct{})
	var running, maxRunning atomic.Int32
	email := &stubEmail{}
	interview := &stubInterview{}
	srv := queue.NewServer(rdb)
	srv.RegisterHandlers(email, interview, nil)
	srv.RegisterMatchingHandler(queue.MatchingRecalculatorFunc(func(context.Context, uint, uint, string) error {
		n := running.Add(1)
		for {
			m := maxRunning.Load()
			if n <= m || maxRunning.CompareAndSwap(m, n) {
				break
			}
		}
		<-release
		running.Add(-1)
		return nil
	}), client)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	defer close(release)

	// 授業などで多くの人が同時にチャットした状態（メールのワーカーの並行数 4 を超える 6 件）
	for u := uint(1); u <= 6; u++ {
		if err := client.EnqueueChatMatchingRecalc(u, 1, "s"); err != nil {
			t.Fatal(err)
		}
		if err := insp.RunTask(queue.QueueMatching, queue.MatchingRecalcTaskID(u, "s")); err != nil {
			t.Fatal(err)
		}
	}
	if !waitUntil(5*time.Second, func() bool { return running.Load() == 2 }) {
		t.Fatalf("再マッチングが専用の枠（2 件）で動いていない: running=%d", running.Load())
	}

	if err := client.EnqueueEmailVerification(1, "t"); err != nil {
		t.Fatal(err)
	}
	if err := client.EnqueueInterviewReport(42); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(5*time.Second, func() bool { return email.verificationCalls.Load() == 1 && interview.calls.Load() == 1 }) {
		t.Fatalf("再マッチングで枠が埋まり、メール・面接レポートが待たされた: email=%d report=%d",
			email.verificationCalls.Load(), interview.calls.Load())
	}
	if n := maxRunning.Load(); n != 2 {
		t.Fatalf("同時に動いた再マッチング = %d, want 2（専用の枠の数）", n)
	}
}

// 計算が終わってからジョブが completed になるまで（まだ active）の間に来た投入も取りこぼさず、後続として1回実行する（SOCAIAGENT-954）。
func TestMatchingRecalc_EnqueueJustBeforeCompletionRunsFollowUp(t *testing.T) {
	rdb := newMiniRedis(t)
	client := queue.NewClient(rdb)
	defer client.Close()
	insp := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	defer insp.Close()

	var calls atomic.Int32
	srv := queue.NewServer(rdb)
	srv.RegisterMatchingHandler(queue.MatchingRecalculatorFunc(func(context.Context, uint, uint, string) error {
		calls.Add(1)
		return nil
	}), client)
	var injected atomic.Bool
	restore := queue.SetMatchingRecalcBeforeReturnForTest(func() {
		// 最初の実行が返る直前に、新しい会話の投入が来た（ジョブは active なので後続フラグだけ残る）
		if injected.CompareAndSwap(false, true) {
			if err := client.EnqueueChatMatchingRecalc(7, 3, "chat-1"); err != nil {
				t.Errorf("投入に失敗: %v", err)
			}
		}
	})
	defer restore()
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()

	id := queue.MatchingRecalcTaskID(7, "chat-1")
	if err := client.EnqueueChatMatchingRecalc(7, 3, "chat-1"); err != nil {
		t.Fatal(err)
	}
	if err := insp.RunTask(queue.QueueMatching, id); err != nil {
		t.Fatal(err)
	}
	// 後続は ProcessIn(10秒) の scheduled で入る。入ったのを確かめてから即時実行する。
	if !waitUntil(5*time.Second, func() bool {
		info, err := insp.GetTaskInfo(queue.QueueMatching, id)
		return calls.Load() == 1 && err == nil && info.State == asynq.TaskStateScheduled
	}) {
		info, err := insp.GetTaskInfo(queue.QueueMatching, id)
		t.Fatalf("終わり際の投入の後続が入らない（取りこぼし）: calls=%d info=%v err=%v", calls.Load(), info, err)
	}
	if err := insp.RunTask(queue.QueueMatching, id); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(5*time.Second, func() bool { return calls.Load() == 2 }) {
		t.Fatalf("後続が実行されない: calls=%d", calls.Load())
	}
}

// 組織 ID の違う経路（チャットと面接）から同じセッションを投入しても、品質評価の印は同じ枠で取り出される（SOCAIAGENT-954）。
func TestMatchingRecalc_QualityMarkIgnoresOrganization(t *testing.T) {
	rdb := newMiniRedis(t)
	client := queue.NewClient(rdb)
	defer client.Close()
	insp := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	defer insp.Close()

	quality := &countingQuality{}
	srv := queue.NewServer(rdb)
	srv.RegisterHandlers(nil, nil, quality)
	var orgs []uint
	orgSeen := make(chan uint, 4)
	srv.RegisterMatchingHandler(queue.MatchingRecalculatorFunc(func(_ context.Context, _ uint, org uint, _ string) error {
		orgSeen <- org
		return nil
	}), client)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()

	// 面接（組織 5）の投入が先に入り、チャット（認証情報の組織 0）の投入はそれに束ねられる
	if err := client.EnqueueMatchingRecalc(7, 5, "s1"); err != nil {
		t.Fatal(err)
	}
	if err := client.EnqueueChatMatchingRecalc(7, 0, "s1"); err != nil {
		t.Fatal(err)
	}
	if err := insp.RunTask(queue.QueueMatching, queue.MatchingRecalcTaskID(7, "s1")); err != nil {
		t.Fatal(err)
	}
	select {
	case org := <-orgSeen:
		orgs = append(orgs, org)
	case <-time.After(5 * time.Second):
		t.Fatal("計算が実行されない")
	}
	if !waitUntil(5*time.Second, func() bool { return quality.count() == 1 }) {
		t.Fatalf("チャットの投入で残した印が取り出されず、品質評価が投入されない: %d 回", quality.count())
	}
	if fmt.Sprint(orgs) != "[5]" {
		t.Fatalf("費用の配賦先 = %v, want 先に入った面接の組織 [5]", orgs)
	}
}

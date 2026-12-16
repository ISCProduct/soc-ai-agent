package queue_test

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"Backend/internal/infrastructure/redisx"
	"Backend/internal/queue"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

type countingQuality struct {
	mu    sync.Mutex
	calls []string
}

func (q *countingQuality) RunDiagnosisQuality(_ context.Context, userID uint, sessionID string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.calls = append(q.calls, fmt.Sprintf("%d:%s", userID, sessionID))
	return nil
}

func (q *countingQuality) count() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.calls)
}

// 実 Redis + 実 asynq サーバ 2 台（本番の 2 タスク構成）で、チャット後の再マッチングを確かめる（SOCAIAGENT-954）。
//   - 2 つのクライアントから同じセッションを同時に投入しても、同時に動く計算は 1 件
//   - 実行中に来た投入は、終了後に 1 回だけ実行する
//   - 品質評価は、最新の会話で計算した後に 1 回だけ投入する。面接・履歴書からの投入では投入しない
//
// REDIS_INTEGRATION_URL が無ければ Skip（CI は Redis なし）。遅延(10秒)を実時間で待つので数十秒かかる。
func TestIntegration_ChatMatchingRecalc_TwoTasks(t *testing.T) {
	url := os.Getenv("REDIS_INTEGRATION_URL")
	if url == "" {
		t.Skip("REDIS_INTEGRATION_URL 未設定")
	}
	opt, err := redisx.ParseOptions(url)
	if err != nil {
		t.Fatal(err)
	}
	newRDB := func() *redis.Client {
		rdb := redis.NewClient(opt)
		t.Cleanup(func() { _ = rdb.Close() })
		return rdb
	}
	// タスクごとに別の接続・クライアント・ワーカーを持つ（同じ Redis を共有する）
	rdbA, rdbB := newRDB(), newRDB()
	clientA, clientB := queue.NewClient(rdbA), queue.NewClient(rdbB)
	t.Cleanup(func() { _ = clientA.Close(); _ = clientB.Close() })
	inspector := asynq.NewInspector(queue.RedisOptFromClient(rdbA))
	t.Cleanup(func() { _ = inspector.Close() })

	user := uint(time.Now().UnixNano()%1_000_000) + 1 // 他の実行と衝突しない対象
	const org, sid = uint(4), "it-chat-954"
	t.Cleanup(func() {
		ctx := context.Background()
		_ = inspector.DeleteTask(queue.QueueDefault, queue.MatchingRecalcTaskID(user, org, sid))
		_ = rdbA.Del(ctx, fmt.Sprintf("matching:recalc:pending:%d:%d:%s", user, org, sid),
			fmt.Sprintf("matching:recalc:quality:%d:%d:%s", user, org, sid)).Err()
	})

	var calls, running, maxRunning atomic.Int32
	started := make(chan struct{}, 8)
	release := make(chan struct{}, 8)
	calc := queue.MatchingRecalculatorFunc(func(_ context.Context, u, o uint, s string) error {
		if u != user || o != org || s != sid {
			return nil
		}
		calls.Add(1)
		n := running.Add(1)
		for {
			m := maxRunning.Load()
			if n <= m || maxRunning.CompareAndSwap(m, n) {
				break
			}
		}
		started <- struct{}{}
		<-release
		running.Add(-1)
		return nil
	})
	quality := &countingQuality{}
	for _, pair := range []struct {
		rdb *redis.Client
		qc  *queue.Client
	}{{rdbA, clientA}, {rdbB, clientB}} {
		srv := queue.NewServer(pair.rdb)
		srv.RegisterHandlers(nil, nil, quality)
		srv.RegisterMatchingHandler(calc, pair.qc)
		if err := srv.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(srv.Shutdown)
	}

	// 1) 2 つのタスクから同時に投入しても、待機中の 1 件に束ねる。
	var wg sync.WaitGroup
	for i := range 10 {
		c := clientA
		if i%2 == 1 {
			c = clientB
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := c.EnqueueChatMatchingRecalc(user, org, sid); err != nil {
				t.Errorf("投入に失敗: %v", err)
			}
		}()
	}
	wg.Wait()
	info, err := inspector.GetTaskInfo(queue.QueueDefault, queue.MatchingRecalcTaskID(user, org, sid))
	if err != nil || info.State != asynq.TaskStateScheduled {
		t.Fatalf("待機（scheduled）で 1 件のはず: %v %+v", err, info)
	}

	// 2) 遅延が過ぎて実行中になったら、もう一方のタスクから投入しても並走しない（後続フラグだけ残る）。
	select {
	case <-started:
	case <-time.After(30 * time.Second):
		t.Fatal("遅延後に実行されない")
	}
	for range 3 {
		if err := clientB.EnqueueChatMatchingRecalc(user, org, sid); err != nil {
			t.Fatalf("実行中の投入は成功するはず: %v", err)
		}
	}
	time.Sleep(2 * time.Second)
	if n := running.Load(); n != 1 {
		t.Fatalf("同時に動いている計算 = %d, want 1", n)
	}
	release <- struct{}{}

	// 3) 後続がちょうど 1 回だけ実行される。品質評価はまだ投入しない（後続で最新の会話を計算するため）。
	select {
	case <-started:
	case <-time.After(40 * time.Second):
		t.Fatal("後続が実行されない（取りこぼし）")
	}
	if n := quality.count(); n != 0 {
		t.Fatalf("後続の前に品質評価を %d 回投入した", n)
	}
	release <- struct{}{}

	// 4) 後続の成功後に、品質評価がちょうど 1 回だけ実行される。
	deadline := time.Now().Add(20 * time.Second)
	for quality.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	time.Sleep(3 * time.Second)
	if n := calls.Load(); n != 2 {
		t.Fatalf("計算の回数 = %d, want 2（束ね 1 + 後続 1）", n)
	}
	if n := maxRunning.Load(); n != 1 {
		t.Fatalf("同時に動いた計算の最大 = %d, want 1", n)
	}
	if n := quality.count(); n != 1 {
		t.Fatalf("品質評価の回数 = %d, want 1", n)
	}

	// 5) 面接・履歴書からの投入（EnqueueMatchingRecalc）では、計算しても品質評価を投入しない。
	if err := clientA.EnqueueMatchingRecalc(user, org, sid); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(30 * time.Second):
		t.Fatal("面接からの再計算が実行されない")
	}
	release <- struct{}{}
	time.Sleep(3 * time.Second)
	if n := quality.count(); n != 1 {
		t.Fatalf("面接からの再計算で品質評価を投入した: %d 回", n)
	}
}

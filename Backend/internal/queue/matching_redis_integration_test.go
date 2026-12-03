package queue_test

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"Backend/internal/infrastructure/redisx"
	"Backend/internal/queue"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

// 実 Redis + 実 asynq サーバでの再マッチング重複束ね確認（SOCAIAGENT-824）。
// REDIS_INTEGRATION_URL が無ければ Skip（CI は Redis なし）。遅延(10秒)を実時間で待つので十数秒かかる。
func TestIntegration_MatchingRecalc_CoalesceAndFollowUp(t *testing.T) {
	url := os.Getenv("REDIS_INTEGRATION_URL")
	if url == "" {
		t.Skip("REDIS_INTEGRATION_URL 未設定")
	}
	opt, err := redisx.ParseOptions(url)
	if err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(opt)
	t.Cleanup(func() { _ = rdb.Close() }) // defer だと下の t.Cleanup（残ジョブ削除）より先に閉じてしまう
	client := queue.NewClient(rdb)
	t.Cleanup(func() { _ = client.Close() })
	inspector := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	t.Cleanup(func() { _ = inspector.Close() })

	user := uint(time.Now().Unix() % 1_000_000) // 他の実行と衝突しない対象
	const sid = "it-chat"
	t.Cleanup(func() {
		_ = inspector.DeleteTask(queue.QueueDefault, queue.MatchingRecalcTaskID(user, 1, sid))
		_ = rdb.Del(context.Background(), fmt.Sprintf("matching:recalc:pending:%d:%d:%s", user, 1, sid))
	})

	var calls atomic.Int32
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	srv := queue.NewServer(rdb)
	srv.RegisterMatchingHandler(queue.MatchingRecalculatorFunc(
		func(context.Context, uint, uint, string) error {
			calls.Add(1)
			started <- struct{}{}
			<-release
			return nil
		}), client)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()

	// 1) 待機中の連投は 1 件に束ねる。
	for range 5 {
		if err := client.EnqueueMatchingRecalc(user, 1, sid); err != nil {
			t.Fatal(err)
		}
	}
	info, err := inspector.GetTaskInfo(queue.QueueDefault, queue.MatchingRecalcTaskID(user, 1, sid))
	if err != nil || info.State != asynq.TaskStateScheduled {
		t.Fatalf("待機（scheduled）で 1 件のはず: %v %+v", err, info)
	}

	// 2) 遅延が過ぎて実行中になるのを待つ。
	select {
	case <-started:
	case <-time.After(30 * time.Second):
		t.Fatal("遅延後に実行されない")
	}
	// 3) 実行中に更新が来たら後続を残し、さらに来ても 1 件に束ねる。
	for range 3 {
		if err := client.EnqueueMatchingRecalc(user, 1, sid); err != nil {
			t.Fatalf("実行中の投入は成功するはず: %v", err)
		}
	}
	pendingKey := fmt.Sprintf("matching:recalc:pending:%d:%d:%s", user, 1, sid)
	if n, err := rdb.Exists(context.Background(), pendingKey).Result(); err != nil || n != 1 {
		t.Fatalf("後続 pending フラグが立っているはず: err=%v n=%d", err, n)
	}
	close(release)

	// 4) 後続がちょうど 1 回だけ実行される（合計 2 回）。
	select {
	case <-started:
	case <-time.After(40 * time.Second):
		t.Fatal("後続が実行されない（取りこぼし）")
	}
	time.Sleep(3 * time.Second)
	if n := calls.Load(); n != 2 {
		t.Fatalf("実行回数 = %d, want 2（束ね1 + 後続1）", n)
	}

	// 5) 完了済み(Retention 中)の同一 ID があっても新しい要求は入る。
	if err := client.EnqueueMatchingRecalc(user, 1, sid); err != nil {
		t.Fatalf("完了済みと衝突して投入できない: %v", err)
	}
	if info, err := inspector.GetTaskInfo(queue.QueueDefault, queue.MatchingRecalcTaskID(user, 1, sid)); err != nil || info.State != asynq.TaskStateScheduled {
		t.Fatalf("完了後の再投入が scheduled になっていない: %v %+v", err, info)
	}
}

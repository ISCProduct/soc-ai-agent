package queue_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"Backend/internal/queue"

	"github.com/alicebob/miniredis/v2"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

func newMiniRedis(t *testing.T) *redis.Client {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// 再マッチングは ID だけをペイロードに載せ、同じ対象の二重投入は1件にまとまる。
func TestEnqueueMatchingRecalcPayloadAndDedup(t *testing.T) {
	rdb := newMiniRedis(t)
	client := queue.NewClient(rdb)
	defer client.Close()

	for i := range 3 {
		if err := client.EnqueueMatchingRecalc(7, 3, "chat-1"); err != nil {
			t.Fatalf("%d回目: 重複は成功扱いのはず: %v", i+1, err)
		}
	}
	// 組織 ID が経路で食い違っても（チャットは認証情報、面接はセッションの組織）、同じ枠に束ねる（SOCAIAGENT-954）。
	if err := client.EnqueueMatchingRecalc(7, 9, "chat-1"); err != nil {
		t.Fatalf("組織 ID の違う重複も成功扱いのはず: %v", err)
	}
	if err := client.EnqueueMatchingRecalc(8, 3, "chat-2"); err != nil {
		t.Fatal(err)
	}

	inspector := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	defer inspector.Close()
	tasks, err := inspector.ListScheduledTasks(queue.QueueMatching)
	if err != nil {
		t.Fatal(err)
	}
	got := map[uint]int{}
	for _, tk := range tasks {
		if tk.Type != queue.TaskMatchingRecalc {
			continue
		}
		var p queue.MatchingRecalcPayload
		if err := json.Unmarshal(tk.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p.UserID == 7 && (p.OrganizationID != 3 || p.SessionID != "chat-1") {
			t.Fatalf("payload=%+v", p)
		}
		got[p.UserID]++
		// 試行は 3 回（1 回の上限が 30 分なので、失敗が続く 1 件が枠を長く握らないように）
		if tk.MaxRetry != 2 || tk.Queue != queue.QueueMatching {
			t.Fatalf("MaxRetry=%d queue=%s, want 2 と matching", tk.MaxRetry, tk.Queue)
		}
	}
	if got[7] != 1 || got[8] != 1 {
		t.Fatalf("件数 user7=%d user8=%d（7は1件に束ね、8は別ジョブ）", got[7], got[8])
	}
}

// ハンドラが成功・リトライ対象エラー・リトライ不要エラーを正しく返し、worker 経由でも実行される。
func TestMatchingRecalcHandler(t *testing.T) {
	rdb := newMiniRedis(t)
	client := queue.NewClient(rdb)
	defer client.Close()

	var calls atomic.Int32
	var lastUser, lastOrg atomic.Uint32
	srv := queue.NewServer(rdb)
	srv.RegisterMatchingHandler(queue.MatchingRecalculatorFunc(
		func(_ context.Context, userID, orgID uint, sessionID string) error {
			calls.Add(1)
			lastUser.Store(uint32(userID))
			lastOrg.Store(uint32(orgID))
			if sessionID != "chat-1" {
				return errors.New("unexpected session")
			}
			return nil
		}), client)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()

	if err := client.EnqueueMatchingRecalc(7, 3, "chat-1"); err != nil {
		t.Fatal(err)
	}
	insp := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	defer insp.Close()
	if err := insp.RunTask(queue.QueueMatching, queue.MatchingRecalcTaskID(7, "chat-1")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if calls.Load() != 1 || lastUser.Load() != 7 || lastOrg.Load() != 3 {
		t.Fatalf("calls=%d user=%d org=%d", calls.Load(), lastUser.Load(), lastOrg.Load())
	}
}

func TestHandleMatchingRecalcErrors(t *testing.T) {
	boom := errors.New("db down")
	tests := []struct {
		name        string
		payload     []byte
		recalc      queue.MatchingRecalculator
		wantErr     bool
		wantNoRetry bool
	}{
		{"成功", []byte(`{"user_id":1,"organization_id":2,"session_id":"s"}`),
			queue.MatchingRecalculatorFunc(func(context.Context, uint, uint, string) error { return nil }), false, false},
		{"一時的な失敗はリトライ対象", []byte(`{"user_id":1,"session_id":"s"}`),
			queue.MatchingRecalculatorFunc(func(context.Context, uint, uint, string) error { return boom }), true, false},
		{"壊れたペイロードはリトライしない", []byte(`{`),
			queue.MatchingRecalculatorFunc(func(context.Context, uint, uint, string) error { return nil }), true, true},
		{"未注入はエラー", []byte(`{"user_id":1,"session_id":"s"}`), nil, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := queue.HandleMatchingRecalcForTest(tt.recalc)(context.Background(),
				asynq.NewTask(queue.TaskMatchingRecalc, tt.payload))
			if (err != nil) != tt.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, tt.wantErr)
			}
			if tt.wantNoRetry != errors.Is(err, asynq.SkipRetry) {
				t.Fatalf("SkipRetry=%v want=%v err=%v", errors.Is(err, asynq.SkipRetry), tt.wantNoRetry, err)
			}
		})
	}
}

// 実行中（スコアを読み終えた後）に来た更新は捨てず、後続ジョブとして必ず残る。
func TestEnqueueMatchingRecalcWhileActiveKeepsFollowUp(t *testing.T) {
	rdb := newMiniRedis(t)
	client := queue.NewClient(rdb)
	defer client.Close()
	inspector := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	defer inspector.Close()

	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	srv := queue.NewServer(rdb)
	srv.RegisterMatchingHandler(queue.MatchingRecalculatorFunc(
		func(context.Context, uint, uint, string) error {
			if calls.Add(1) == 1 {
				close(started)
				<-release
			}
			return nil
		}), client)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()

	if err := client.EnqueueMatchingRecalc(7, 3, "chat-1"); err != nil {
		t.Fatal(err)
	}
	// 待機中の重複は1件に束ねる。
	if err := client.EnqueueMatchingRecalc(7, 3, "chat-1"); err != nil {
		t.Fatal(err)
	}
	if err := inspector.RunTask(queue.QueueMatching, queue.MatchingRecalcTaskID(7, "chat-1")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("ジョブが実行中にならない")
	}

	// 実行中に新しい更新が来た（並走ジョブは作らず pending フラグだけ）。
	if err := client.EnqueueMatchingRecalc(7, 3, "chat-1"); err != nil {
		t.Fatalf("実行中の投入は成功し後続を残すはず: %v", err)
	}
	if err := client.EnqueueMatchingRecalc(7, 3, "chat-1"); err != nil {
		t.Fatalf("後続が待機中なら束ねて成功: %v", err)
	}
	if n, err := rdb.Exists(context.Background(), "matching:recalc:pending:7:chat-1").Result(); err != nil || n != 1 {
		t.Fatalf("pending フラグが立っていない: err=%v n=%d", err, n)
	}
	if scheduled, err := inspector.ListScheduledTasks(queue.QueueMatching); err != nil {
		t.Fatal(err)
	} else if len(scheduled) != 0 {
		t.Fatalf("実行中に並走用の scheduled ジョブを作らない: %d 件", len(scheduled))
	}
	close(release)

	// 後続は同じ TaskID で ProcessIn(10秒) の scheduled として投入される。10秒待つと、asynq が
	// scheduled を pending へ移す間隔（数秒）次第で15秒を超えて不安定になるので、scheduled に
	// なったのを確かめてから最初のジョブと同じく即時実行する。
	id := queue.MatchingRecalcTaskID(7, "chat-1")
	deadline := time.Now().Add(5 * time.Second)
	for {
		info, err := inspector.GetTaskInfo(queue.QueueMatching, id)
		if err == nil && info.State == asynq.TaskStateScheduled {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("後続が scheduled で投入されない: info=%v err=%v", info, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := inspector.RunTask(queue.QueueMatching, id); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if calls.Load() != 2 {
		t.Fatalf("後続が1回だけ実行されるはず calls=%d", calls.Load())
	}
}

package queue_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"Backend/internal/queue"

	"github.com/alicebob/miniredis/v2"
	"github.com/hibiken/asynq"
)

// SOCAIAGENT-1087: 合成データだけで各キュー×各状態のタスクを作り、Snapshot の集計と明細を確かめる。
func TestSnapshot(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	opt := asynq.RedisClientOpt{Addr: mr.Addr()}

	client := asynq.NewClient(opt)
	defer client.Close()
	insp := asynq.NewInspector(opt)
	defer insp.Close()

	const secretPayload = `{"token":"SYNTHETIC-PAYLOAD-SECRET"}`
	enqueue := func(typ, q string, opts ...asynq.Option) {
		t.Helper()
		opts = append(opts, asynq.Queue(q))
		if _, err := client.Enqueue(asynq.NewTask(typ, []byte(secretPayload)), opts...); err != nil {
			t.Fatal(err)
		}
	}

	// サーバーより先に積む: pending（matching キューはサーバーが処理しないので残る）・scheduled
	enqueue("matching:recalculate", queue.QueueMatching)
	enqueue("matching:recalculate", queue.QueueMatching)
	enqueue("email:verification", queue.QueueCritical, asynq.ProcessIn(time.Hour))

	// active / retry / archived はワーカーで作る。
	release := make(chan struct{})
	srv := asynq.NewServer(opt, asynq.Config{
		Concurrency:    10,
		Queues:         map[string]int{queue.QueueDefault: 1, queue.QueueCritical: 1},
		RetryDelayFunc: func(int, error, *asynq.Task) time.Duration { return time.Hour },
		LogLevel:       asynq.FatalLevel,
	})
	mux := asynq.NewServeMux()
	mux.HandleFunc("test:block", func(ctx context.Context, _ *asynq.Task) error {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	})
	mux.HandleFunc("test:retry", func(context.Context, *asynq.Task) error {
		return errors.New("一時的な失敗")
	})
	mux.HandleFunc("email:password_reset", func(context.Context, *asynq.Task) error {
		return fmt.Errorf("送信失敗 to=taro.yamada@example.com %s: %w", strings.Repeat("長", 300), asynq.SkipRetry)
	})
	if err := srv.Start(mux); err != nil {
		t.Fatal(err)
	}
	defer func() { close(release); srv.Shutdown() }()

	enqueue("test:block", queue.QueueDefault)
	enqueue("test:retry", queue.QueueDefault, asynq.MaxRetry(3))
	for range 3 {
		enqueue("email:password_reset", queue.QueueCritical)
	}

	waitFor(t, func() bool {
		a, _ := insp.ListArchivedTasks(queue.QueueCritical)
		r, _ := insp.ListRetryTasks(queue.QueueDefault)
		act, _ := insp.ListActiveTasks(queue.QueueDefault)
		return len(a) == 3 && len(r) == 1 && len(act) == 1
	})

	got, err := queue.Snapshot(insp, []string{queue.QueueDefault, queue.QueueCritical, queue.QueueMatching, "unused"}, 2)
	if err != nil {
		t.Fatal(err)
	}

	counts := []struct {
		q, state string
		want     int
	}{
		{queue.QueueMatching, "pending", 2},
		{queue.QueueCritical, "scheduled", 1},
		{queue.QueueCritical, "archived", 3},
		{queue.QueueDefault, "active", 1},
		{queue.QueueDefault, "retry", 1},
		{queue.QueueDefault, "pending", 0},
		{"unused", "archived", 0}, // 一度も使われていないキューは 0 件として扱う
	}
	for _, c := range counts {
		if n := got.Counts[c.q][c.state]; n != c.want {
			t.Errorf("Counts[%s][%s] = %d, want %d", c.q, c.state, n, c.want)
		}
	}
	if n := got.ByType[queue.QueueCritical]["archived"]["email:password_reset"]; n != 3 {
		t.Errorf("ByType archived email:password_reset = %d, want 3", n)
	}
	if n := got.ByType[queue.QueueMatching]["pending"]["matching:recalculate"]; n != 2 {
		t.Errorf("ByType pending matching:recalculate = %d, want 2", n)
	}

	// 明細は retry・archived の最新 2 件だけ（件数は全件）
	if len(got.Failures) != 2 {
		t.Fatalf("Failures = %d, want 2", len(got.Failures))
	}
	for i, f := range got.Failures {
		if f.LastFailedAt.IsZero() {
			t.Errorf("Failures[%d].LastFailedAt is zero", i)
		}
		if i > 0 && f.LastFailedAt.After(got.Failures[i-1].LastFailedAt) {
			t.Errorf("Failures が新しい順でない")
		}
		if n := len([]rune(f.LastErr)); n > 200 {
			t.Errorf("LastErr が %d 文字（200 以内であること）", n)
		}
	}
	var archived *queue.FailedTask
	for i := range got.Failures {
		if got.Failures[i].State == "archived" {
			archived = &got.Failures[i]
		}
	}
	if archived == nil {
		t.Fatal("archived の明細が無い")
	}
	if archived.Type != "email:password_reset" || archived.Queue != queue.QueueCritical {
		t.Errorf("archived 明細 = %+v", archived)
	}
	if !strings.Contains(archived.LastErr, "t***@example.com") {
		t.Errorf("LastErr のメールアドレスが伏せ字になっていない: %q", archived.LastErr)
	}

	out, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"taro.yamada", "SYNTHETIC-PAYLOAD-SECRET"} {
		if strings.Contains(string(out), leak) {
			t.Errorf("出力に %q が含まれる", leak)
		}
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("タスクが想定の状態にならない")
}

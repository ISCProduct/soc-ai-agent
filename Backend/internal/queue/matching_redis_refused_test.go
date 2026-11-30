package queue_test

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"Backend/internal/infrastructure/redisx"
	"Backend/internal/queue"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

// 接続拒否ではエンキューが即座にエラーを返す（呼び出し側が直接実行へフォールバックできる）。Redis 不要。
func TestEnqueueMatchingRecalc_ConnectionRefused_FailsFast(t *testing.T) {
	opt, err := redisx.ParseOptions("redis://127.0.0.1:1/0")
	if err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(opt)
	defer rdb.Close()
	c := queue.NewClient(rdb)
	defer c.Close()

	t0 := time.Now()
	if err := c.EnqueueMatchingRecalc(1, 1, "refused"); err == nil {
		t.Fatal("接続拒否なのにエンキューが成功した")
	}
	if d := time.Since(t0); d > 3*time.Second {
		t.Fatalf("エンキュー失敗の検出が遅い（リクエストが塞がる）: %v", d)
	}
	t.Logf("失敗検出まで %v", time.Since(t0))
}

// 実コンテナ stop → エンキューが即失敗 → start 後は同じ Client で再び成功（復帰する）。
func TestIntegration_EnqueueMatchingRecalc_StopAndRecover(t *testing.T) {
	url, name := os.Getenv("REDIS_INTEGRATION_URL"), os.Getenv("REDIS_INTEGRATION_DOCKER")
	if url == "" || name == "" {
		t.Skip("REDIS_INTEGRATION_URL / REDIS_INTEGRATION_DOCKER 未設定")
	}
	opt, err := redisx.ParseOptions(url)
	if err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(opt)
	t.Cleanup(func() { _ = rdb.Close() })
	c := queue.NewClient(rdb)
	t.Cleanup(func() { _ = c.Close() })
	user := uint(time.Now().Unix() % 1_000_000)
	const sid = "it-stop"
	// 残すと他の結合テストの asynq サーバがこのジョブを拾って呼び出し回数を狂わせるので、必ず消す。
	insp := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	t.Cleanup(func() { _ = insp.Close() })
	t.Cleanup(func() {
		for _, id := range []string{sid, sid + "-after"} {
			_ = insp.DeleteTask(queue.QueueDefault, queue.MatchingRecalcTaskID(user, 1, id, 0))
		}
	})

	if err := c.EnqueueMatchingRecalc(user, 1, sid); err != nil {
		t.Fatalf("停止前のエンキュー: %v", err)
	}
	if out, err := exec.Command("docker", "stop", name).CombinedOutput(); err != nil {
		t.Fatalf("docker stop: %v %s", err, out)
	}
	stopped := true
	defer func() {
		if stopped {
			_ = exec.Command("docker", "start", name).Run()
		}
	}()
	t0 := time.Now()
	if err := c.EnqueueMatchingRecalc(user, 1, sid); err == nil {
		t.Fatal("停止中なのにエンキューが成功した")
	}
	if d := time.Since(t0); d > 3*time.Second {
		t.Fatalf("停止中のエンキュー失敗検出が遅い: %v", d)
	}
	t.Logf("停止中の失敗検出 %v", time.Since(t0))

	if out, err := exec.Command("docker", "start", name).CombinedOutput(); err != nil {
		t.Fatalf("docker start: %v %s", err, out)
	}
	stopped = false
	deadline := time.Now().Add(15 * time.Second)
	var last error
	for time.Now().Before(deadline) {
		if last = c.EnqueueMatchingRecalc(user, 1, sid+"-after"); last == nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("start 後 15 秒でエンキューが復帰しない: %v", last)
}

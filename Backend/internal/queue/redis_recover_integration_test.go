package queue_test

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"Backend/internal/infrastructure/redisx"
	"Backend/internal/middleware"
	"Backend/internal/queue"
)

// 起動時に Redis が落ちていても、後から Redis が起きれば再起動なしで共有制限・asynq が Redis で動くこと。
// docker で redis:7-alpine を起動する。REDIS_INTEGRATION_RECOVER=1 のときだけ実行（CI は Skip）。
func TestIntegration_RedisDownAtStartup_RecoversWithoutRestart(t *testing.T) {
	if os.Getenv("REDIS_INTEGRATION_RECOVER") == "" {
		t.Skip("REDIS_INTEGRATION_RECOVER 未設定")
	}
	const name, port = "it-redis-recover", "56395"
	_ = exec.Command("docker", "rm", "-f", name).Run()
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })

	t.Setenv("REDIS_URL", "redis://127.0.0.1:"+port+"/0")
	rdb := redisx.NewFromEnv() // Redis 停止中
	if rdb == nil {
		t.Fatal("起動時に不通でもクライアントは返るべき")
	}
	defer rdb.Close()

	email := &stubEmail{}
	srv := queue.NewServer(rdb)
	srv.RegisterHandlers(email, &stubInterview{}, nil)
	if err := srv.Start(); err != nil { // 不通のまま起動してもパニックしない
		t.Fatal(err)
	}
	defer srv.Shutdown()
	c := queue.NewClient(rdb)
	defer c.Close()
	rl := middleware.NewRedisRateLimiter(rdb, "recover", time.Minute, 2)

	// 不通中: 投入は失敗（呼び出し側がフォールバックする）、制限はメモリ
	if err := c.EnqueueEmailVerification(queue.EmailVerificationPayload{UserID: 1, Email: "a@example.invalid", Token: "t"}); err == nil {
		t.Fatal("Redis 停止中の投入が成功した")
	}
	first, second, third := rl.Allow("k"), rl.Allow("k"), rl.Allow("k")
	if !first || !second || third {
		t.Fatal("不通中はメモリで上限 2 が効くべき")
	}

	if out, err := exec.Command("docker", "run", "-d", "--rm", "--name", name, "-p", "127.0.0.1:"+port+":6379", "redis:7-alpine").CombinedOutput(); err != nil {
		t.Fatalf("docker run: %v %s", err, out)
	}
	deadline := time.Now().Add(20 * time.Second)
	for rdb.Ping(context.Background()).Err() != nil {
		if time.Now().After(deadline) {
			t.Fatal("復旧後も同じクライアントで繋がらない")
		}
		time.Sleep(200 * time.Millisecond)
	}

	// 復旧後: 同じクライアント・ワーカーで投入→実行できる
	deadline = time.Now().Add(30 * time.Second)
	for {
		if err := c.EnqueueEmailVerification(queue.EmailVerificationPayload{UserID: 1, Email: "a@example.invalid", Token: "t"}); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("復旧後も asynq の投入が成功しない")
		}
		time.Sleep(200 * time.Millisecond)
	}
	for email.verificationCalls.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("不通で起動した asynq ワーカーが復旧後に実行しない")
		}
		time.Sleep(100 * time.Millisecond)
	}
	// 復旧後の制限は Redis で数える
	first, second, third = rl.Allow("k"), rl.Allow("k"), rl.Allow("k")
	if !first || !second || third {
		t.Fatal("復旧後は Redis で上限 2 が効くべき")
	}
	if n, _ := rdb.Exists(context.Background(), "ratelimit:recover:k").Result(); n != 1 {
		t.Fatal("復旧後の判定が Redis に記録されていない")
	}
}

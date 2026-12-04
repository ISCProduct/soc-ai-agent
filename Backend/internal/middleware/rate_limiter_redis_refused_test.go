package middleware_test

import (
	"context"
	"os"
	"testing"
	"time"

	"Backend/internal/infrastructure/redisx"

	"github.com/redis/go-redis/v9"
)

// 接続拒否（誰も listen していないポート）でも即座にメモリ判定へ切り替わり、上限が効くこと。
// Redis 不要（常時実行）。
func TestRateLimiter_ConnectionRefused_FallsBackFast(t *testing.T) {
	opt, err := redisx.ParseOptions("redis://127.0.0.1:1/0")
	if err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(opt)
	t.Cleanup(func() { _ = rdb.Close() })

	l := newTaskLimiter(t, rdb, time.Minute, 3)
	t0 := time.Now()
	for i := range 3 {
		if !l.Allow("refused") {
			t.Fatalf("%d 回目が拒否", i+1)
		}
	}
	if l.Allow("refused") {
		t.Fatal("接続拒否中に上限を超えて許可された")
	}
	if d := time.Since(t0); d > time.Second {
		t.Fatalf("接続拒否中の4回判定が遅い: %v", d)
	}
}

// 実コンテナを stop → start する。REDIS_INTEGRATION_URL / REDIS_INTEGRATION_DOCKER が必要。
func TestIntegration_RateLimiter_FallbackWhileStoppedAndRecover(t *testing.T) {
	rdb := realRedisClient(t)
	if os.Getenv("REDIS_INTEGRATION_DOCKER") == "" {
		t.Skip("REDIS_INTEGRATION_DOCKER 未設定")
	}
	ctx := context.Background()
	key := "it-stop-" + time.Now().Format("150405.000000")
	defer rdb.Del(ctx, "ratelimit:login:"+key)

	l := newTaskLimiter(t, rdb, time.Minute, 3)
	if !l.Allow(key) {
		t.Fatal("初回拒否")
	}
	dockerCtl(t, "stop")
	stopped := true
	defer func() {
		if stopped {
			dockerCtl(t, "start")
		}
	}()
	t0 := time.Now()
	for i := range 3 {
		t1 := time.Now()
		ok := l.Allow(key)
		t.Logf("停止中 %d 回目 %v 所要 %v", i+1, ok, time.Since(t1))
		if !ok {
			t.Fatalf("停止中 %d 回目が拒否", i+1)
		}
	}
	if l.Allow(key) {
		t.Fatal("停止中に上限を超えて許可された")
	}
	if d := time.Since(t0); d > time.Second {
		t.Fatalf("停止中の4回判定が遅い: %v", d)
	}

	dockerCtl(t, "start")
	stopped = false
	// 再起動直後は接続できるまで待つ（コンテナ起動 + go-redis 再接続）。
	deadline := time.Now().Add(10 * time.Second)
	for rdb.Ping(ctx).Err() != nil {
		if time.Now().After(deadline) {
			t.Fatal("start 後 10 秒で Redis に再接続できない")
		}
		time.Sleep(100 * time.Millisecond)
	}
	rdb.Del(ctx, "ratelimit:login:"+key)
	// メモリ側は上限到達済み。3回通れば Redis 判定へ戻っている。
	for i := range 3 {
		if !l.Allow(key) {
			t.Fatalf("復旧後 %d 回目が拒否（メモリ判定のまま）", i+1)
		}
	}
	if l.Allow(key) {
		t.Fatal("復旧後 Redis で上限超過が許可された")
	}
}

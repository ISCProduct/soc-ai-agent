package middleware_test

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"Backend/internal/infrastructure/redisx"
	"Backend/internal/middleware"

	"github.com/redis/go-redis/v9"
)

// 実 Redis での確認（SOCAIAGENT-822）。環境変数が無ければ Skip（CI は Redis なし）。
//
//	REDIS_INTEGRATION_URL=redis://localhost:56379/0
//	REDIS_INTEGRATION_DOCKER=<docker pause/unpause するコンテナ名>（任意。無ければ障害時テストは Skip）
func realRedisClient(t *testing.T) *redis.Client {
	t.Helper()
	url := os.Getenv("REDIS_INTEGRATION_URL")
	if url == "" {
		t.Skip("REDIS_INTEGRATION_URL 未設定")
	}
	opt, err := redisx.ParseOptions(url)
	if err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(opt)
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// newTaskLimiter は「1タスク分」の制限器（インメモリ元 + Redis 差し替え）を作る。
func newTaskLimiter(t *testing.T, rdb *redis.Client, window time.Duration, max int) middleware.KeyRateLimiter {
	t.Helper()
	// UseRedisRateLimiters は全グローバル制限器を差し替えるので、全部を元に戻す（他テストへ漏らさない）。
	origs := []*middleware.KeyRateLimiter{
		&middleware.LoginRateLimiter, &middleware.PasswordResetRateLimiter, &middleware.VerificationResendRateLimiter,
		&middleware.VerificationResendEmailRateLimiter, &middleware.GuestCreateRateLimiter, &middleware.RegistrationRequestRateLimiter,
		&middleware.RegistrationRequestEmailRateLimiter, &middleware.GuestAIRateLimiter, &middleware.AuthenticatedAIRateLimiter,
		&middleware.GuestAIGlobalRateLimiter, &middleware.CorrelationMapRateLimiter, &middleware.CompanyEntryRateLimiter,
		&middleware.ContactRateLimiter, &middleware.ContactGlobalRateLimiter,
	}
	saved := make([]middleware.KeyRateLimiter, len(origs))
	for i, p := range origs {
		saved[i] = *p
	}
	t.Cleanup(func() {
		for i, p := range origs {
			*p = saved[i]
		}
	})
	middleware.LoginRateLimiter = middleware.NewRateLimiter(window, max)
	middleware.UseRedisRateLimiters(rdb)
	return middleware.LoginRateLimiter
}

func TestIntegration_RateLimiter_SharedAndTTL(t *testing.T) {
	rdbA, rdbB := realRedisClient(t), realRedisClient(t)
	ctx := context.Background()
	key := "it-" + time.Now().Format("150405.000000")
	defer rdbA.Del(ctx, "ratelimit:login:"+key)

	a := newTaskLimiter(t, rdbA, 2*time.Second, 4)
	b := newTaskLimiter(t, rdbB, 2*time.Second, 4)
	for i := range 2 {
		if !a.Allow(key) || !b.Allow(key) {
			t.Fatalf("round %d: 上限内なのに拒否", i+1)
		}
	}
	if a.Allow(key) || b.Allow(key) {
		t.Fatal("2インスタンス合算で上限超過のはずが許可された")
	}
	if ttl := rdbA.TTL(ctx, "ratelimit:login:"+key).Val(); ttl <= 0 {
		t.Fatalf("TTL が付いていない: %v", ttl)
	}
	// 窓が過ぎればスライディングウィンドウで再び許可される。
	time.Sleep(2200 * time.Millisecond)
	if !a.Allow(key) {
		t.Fatal("窓経過後も拒否されている")
	}
}

func dockerCtl(t *testing.T, verb string) {
	t.Helper()
	if out, err := exec.Command("docker", verb, os.Getenv("REDIS_INTEGRATION_DOCKER")).CombinedOutput(); err != nil {
		t.Fatalf("docker %s: %v %s", verb, err, out)
	}
}

func TestIntegration_RateLimiter_FallbackWhilePausedAndRecover(t *testing.T) {
	rdb := realRedisClient(t)
	if os.Getenv("REDIS_INTEGRATION_DOCKER") == "" {
		t.Skip("REDIS_INTEGRATION_DOCKER 未設定")
	}
	ctx := context.Background()
	key := "it-fb-" + time.Now().Format("150405.000000")
	defer rdb.Del(ctx, "ratelimit:login:"+key)

	l := newTaskLimiter(t, rdb, time.Minute, 3)
	if !l.Allow(key) { // Redis 側に 1 件
		t.Fatal("初回拒否")
	}

	dockerCtl(t, "pause")
	t0 := time.Now()
	paused := true
	defer func() {
		if paused {
			dockerCtl(t, "unpause")
		}
	}()
	// Redis 停止中: メモリに切り替わり、上限(3)で判定が続く。
	for i := range 3 {
		t1 := time.Now()
		ok := l.Allow(key)
		t.Logf("停止中 %d 回目 %v 所要 %v", i+1, ok, time.Since(t1))
		if !ok {
			t.Fatalf("フォールバック中 %d 回目が拒否", i+1)
		}
	}
	if l.Allow(key) {
		t.Fatal("フォールバック中に上限を超えて許可された（制限が外れている）")
	}

	t.Logf("停止中 4 回判定の所要 %v", time.Since(t0))
	if time.Since(t0) > 4*time.Second { // 1回 500ms の ctx 期限が効いていれば約 2 秒
		t.Fatalf("Redis 停止中の判定が遅すぎる（ctx 期限が効いていない）: %v", time.Since(t0))
	}
	dockerCtl(t, "unpause")
	paused = false
	time.Sleep(500 * time.Millisecond)
	// 停止中に送ったコマンドが復旧後に遅れて実行され、Redis 側が多めに数えることがある（制限側に倒れるだけ）。
	t.Logf("復旧直後の ZCARD = %d", rdb.ZCard(ctx, "ratelimit:login:"+key).Val())
	// Redis 側を空にして確認する。メモリ側は上限到達済みなので、3回通れば Redis 判定に戻っている。
	rdb.Del(ctx, "ratelimit:login:"+key)
	for i := range 3 {
		if !l.Allow(key) {
			t.Fatalf("復旧後 %d 回目が拒否（メモリ判定のままの疑い）", i+1)
		}
	}
	if l.Allow(key) {
		t.Fatal("復旧後、Redis で上限を超えて許可された")
	}
}

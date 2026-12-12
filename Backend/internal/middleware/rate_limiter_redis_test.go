package middleware_test

import (
	"testing"
	"time"

	"Backend/internal/infrastructure/redisx"
	"Backend/internal/middleware"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestRedisRateLimiter_BlocksOverLimit(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()

	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()

	rl := middleware.NewRedisRateLimiter(rdb, "test", time.Minute, 3)
	for i := range 3 {
		if !rl.Allow("ip-a") {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if rl.Allow("ip-a") {
		t.Fatal("4th request should be blocked")
	}
	if !rl.Allow("ip-b") {
		t.Fatal("different key should be independent")
	}
}

func TestRedisRateLimiter_NilClientFailOpen(t *testing.T) {
	rl := middleware.NewRedisRateLimiter(nil, "x", time.Minute, 1)
	if !rl.Allow("k") {
		t.Fatal("nil client should fail-open")
	}
}

func TestConfigureRateLimiters_SwapsGlobals(t *testing.T) {
	origLogin := middleware.LoginRateLimiter
	origReset := middleware.PasswordResetRateLimiter
	t.Cleanup(func() {
		middleware.ConfigureRateLimiters(origLogin, origReset)
	})

	custom := middleware.NewRateLimiter(time.Minute, 1)
	middleware.ConfigureRateLimiters(custom, custom)
	if !middleware.LoginRateLimiter.Allow("k") {
		t.Fatal("first should allow")
	}
	if middleware.LoginRateLimiter.Allow("k") {
		t.Fatal("second should block")
	}
}

// 同じ Redis に繋いだ独立な2インスタンス（別クライアント・別制限器）で、合算して上限になる（SOCAIAGENT-822）。
func TestRedisRateLimiter_TwoInstancesShareLimit(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()

	newInstance := func() *middleware.RedisRateLimiter {
		rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
		t.Cleanup(func() { _ = rdb.Close() })
		return middleware.NewRedisRateLimiter(rdb, "shared", time.Minute, 5)
	}
	a, b := newInstance(), newInstance()

	allowed := 0
	for i := range 10 {
		rl := a
		if i%2 == 1 {
			rl = b
		}
		if rl.Allow("ip") {
			allowed++
		}
	}
	if allowed != 5 {
		t.Fatalf("2インスタンス合算で許可は5回のはずが %d 回", allowed)
	}
}

// 起動時から Redis が不通でも、制限はメモリで効き、Redis が起きたら同じ制限器が Redis で数える。
func TestRedisRateLimiter_DownThenUp_MemoryThenRedis(t *testing.T) {
	mr := miniredis.NewMiniRedis()
	if err := mr.StartAddr("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	addr := mr.Addr()
	mr.Close()

	opt, err := redisx.ParseOptions("redis://" + addr + "/0")
	if err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(opt)
	defer rdb.Close()
	rl := middleware.NewRedisRateLimiter(rdb, "down-up", time.Minute, 3)

	for i := range 3 {
		if !rl.Allow("k") {
			t.Fatalf("不通中 %d 回目が拒否された", i+1)
		}
	}
	if rl.Allow("k") {
		t.Fatal("不通中でも上限（メモリ）で止まるべき（フェイルオープンしない）")
	}

	mr2 := miniredis.NewMiniRedis()
	if err := mr2.StartAddr(addr); err != nil {
		t.Skipf("同じポートを再取得できない: %v", err)
	}
	defer mr2.Close()
	// 復旧後は Redis で数える（メモリの使用済み分は持ち越さない）
	for i := range 3 {
		if !rl.Allow("k") {
			t.Fatalf("復旧後 %d 回目が拒否された", i+1)
		}
	}
	if rl.Allow("k") {
		t.Fatal("復旧後は Redis の上限で止まるべき")
	}
	if !mr2.Exists("ratelimit:down-up:k") {
		t.Fatal("復旧後の判定が Redis に記録されていない")
	}
}

// UseRedisRateLimiters は上限値を引き継いで全グローバル制限器を共有化し、Redis 不通時は元のインメモリで制限を続ける。
func TestUseRedisRateLimiters_KeepsLimitsAndFallsBack(t *testing.T) {
	orig := middleware.GuestAIGlobalRateLimiter
	origPer := middleware.GuestAIRateLimiter
	t.Cleanup(func() {
		middleware.GuestAIGlobalRateLimiter = orig
		middleware.GuestAIRateLimiter = origPer
	})

	// nil（REDIS_URL 未設定）は何も変えない
	middleware.UseRedisRateLimiters(nil)
	if _, ok := middleware.GuestAIRateLimiter.(*middleware.RateLimiter); !ok {
		t.Fatal("nil のときはインメモリのまま")
	}

	middleware.GuestAIGlobalRateLimiter = middleware.NewRateLimiter(time.Hour, 3)
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	middleware.UseRedisRateLimiters(rdb)

	if _, ok := middleware.GuestAIGlobalRateLimiter.(*middleware.RedisRateLimiter); !ok {
		t.Fatal("Redis 版に差し替わるはず")
	}
	for i := range 3 {
		if !middleware.GuestAIGlobalRateLimiter.Allow("global") {
			t.Fatalf("%d 回目は許可", i+1)
		}
	}
	if middleware.GuestAIGlobalRateLimiter.Allow("global") {
		t.Fatal("上限(3)を引き継いで4回目は遮断")
	}

	// Redis 不通: フェイルオープンせず、元のインメモリ(上限3)で止める
	mr.Close()
	for i := range 3 {
		if !middleware.GuestAIGlobalRateLimiter.Allow("k2") {
			t.Fatalf("フォールバック %d 回目は許可", i+1)
		}
	}
	if middleware.GuestAIGlobalRateLimiter.Allow("k2") {
		t.Fatal("Redis 不通でもフォールバックで遮断される")
	}
}

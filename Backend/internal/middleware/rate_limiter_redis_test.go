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

// 2タスク構成（SOCAIAGENT-820）: 別々のクライアント/リミッタ（=別タスク）から
// 同一 Redis に当てても、上限が合算で効くこと。
func TestRedisRateLimiter_SharedAcrossTwoTasks(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()

	newTask := func() (*middleware.RedisRateLimiter, func()) {
		rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
		return middleware.NewRedisRateLimiter(rdb, "login", time.Minute, 4), func() { _ = rdb.Close() }
	}
	taskA, closeA := newTask()
	defer closeA()
	taskB, closeB := newTask()
	defer closeB()

	// 各タスク2回ずつ = 合計4回は許可、どちらの5回目も拒否される。
	for i := range 2 {
		if !taskA.Allow("ip-x") || !taskB.Allow("ip-x") {
			t.Fatalf("round %d: 上限内なのに拒否された", i+1)
		}
	}
	if taskA.Allow("ip-x") {
		t.Fatal("taskA: 合算で上限超過のはずが許可された")
	}
	if taskB.Allow("ip-x") {
		t.Fatal("taskB: 合算で上限超過のはずが許可された")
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

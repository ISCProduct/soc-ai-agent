package interview

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"Backend/internal/infrastructure/redisx"

	"github.com/redis/go-redis/v9"
)

// 接続拒否でも即座にメモリ判定へ切り替わり、全体・学校の上限が効く。Redis 不要（常時実行）。
func TestCapacityGate_ConnectionRefused_FallsBackFast(t *testing.T) {
	opt, err := redisx.ParseOptions("redis://127.0.0.1:1/0")
	if err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(opt)
	t.Cleanup(func() { _ = rdb.Close() })
	g := NewCapacityGate(rdb, 3, time.Hour)
	g.SetOrgLimit(2)
	ctx := context.Background()

	t0 := time.Now()
	for _, id := range []uint{1, 2} {
		if err := g.Acquire(ctx, id, 1); err != nil {
			t.Fatalf("session %d: %v", id, err)
		}
	}
	if err := g.Acquire(ctx, 3, 1); !errors.Is(err, ErrOrgCapacityFull) {
		t.Fatalf("学校上限が効いていない: %v", err)
	}
	g.Release(ctx, 1, 1)
	if err := g.Acquire(ctx, 3, 1); err != nil {
		t.Fatalf("解放後に取れない: %v", err)
	}
	if d := time.Since(t0); d > time.Second {
		t.Fatalf("接続拒否中の判定が遅い: %v", d)
	}
}

// 実コンテナを stop → start。停止中はメモリ判定、start 後は Redis に戻る。
func TestIntegration_CapacityGate_StopFallbackAndRecover(t *testing.T) {
	if os.Getenv("REDIS_INTEGRATION_DOCKER") == "" {
		t.Skip("REDIS_INTEGRATION_DOCKER 未設定")
	}
	ctx := context.Background()
	g, rdb := integrationGate(t, 3, 2, time.Hour)
	if err := g.Acquire(ctx, 10, 1); err != nil {
		t.Fatal(err)
	}
	pauseCtl(t, "stop")
	stopped := true
	defer func() {
		if stopped {
			pauseCtl(t, "start")
		}
	}()
	t0 := time.Now()
	if err := g.Acquire(ctx, 11, 1); err != nil {
		t.Fatalf("停止中 11: %v", err)
	}
	if err := g.Acquire(ctx, 12, 1); err != nil {
		t.Fatalf("停止中 12: %v", err)
	}
	if err := g.Acquire(ctx, 13, 1); !errors.Is(err, ErrOrgCapacityFull) {
		t.Fatalf("停止中も学校上限は効く: %v", err)
	}
	if d := time.Since(t0); d > time.Second {
		t.Fatalf("停止中の3回判定が遅い: %v", d)
	}
	t.Logf("停止中 3 回判定 %v", time.Since(t0))

	pauseCtl(t, "start")
	stopped = false
	deadline := time.Now().Add(10 * time.Second)
	for rdb.Ping(ctx).Err() != nil {
		if time.Now().After(deadline) {
			t.Fatal("start 後 10 秒で再接続できない")
		}
		time.Sleep(100 * time.Millisecond)
	}
	// 再起動した Redis は空（永続化なし）。復旧後に取った枠が Redis に入る。
	if err := g.Acquire(ctx, 20, 2); err != nil {
		t.Fatal(err)
	}
	if rdb.ZScore(ctx, capacityKey, "20").Err() != nil {
		t.Fatal("復旧後の枠が Redis に入っていない")
	}
	g.Release(ctx, 20, 2)
	if err := rdb.ZScore(ctx, capacityKey, "20").Err(); !errors.Is(err, redis.Nil) {
		t.Fatalf("Release で Redis から消えていない: %v", err)
	}
}

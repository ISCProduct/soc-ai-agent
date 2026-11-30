package interview

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// 上限ちょうどまでは入れ、超える1本目は拒否される（Redis あり / なし の両方）。
func TestCapacityGate_Acquire(t *testing.T) {
	const limit = 3
	backends := map[string]func(t *testing.T) *redis.Client{
		"memory": func(*testing.T) *redis.Client { return nil },
		"redis": func(t *testing.T) *redis.Client {
			mr := miniredis.RunT(t)
			return redis.NewClient(&redis.Options{Addr: mr.Addr()})
		},
	}
	for name, mk := range backends {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			g := NewCapacityGate(mk(t), limit, time.Hour)
			for id := uint(1); id <= limit; id++ {
				if err := g.Acquire(ctx, id); err != nil {
					t.Fatalf("%d本目は通るはず: %v", id, err)
				}
			}
			if err := g.Acquire(ctx, 99); !errors.Is(err, ErrCapacityFull) {
				t.Fatalf("上限超過は ErrCapacityFull のはず: %v", err)
			}
			// 既に枠を持つセッションの再取得は枠を増やさず通る
			if err := g.Acquire(ctx, 2); err != nil {
				t.Fatalf("再取得は通るはず: %v", err)
			}
			if n, _ := g.Active(ctx); n != limit {
				t.Fatalf("同時数=%d, want %d", n, limit)
			}
			// 返すと空く
			g.Release(ctx, 1)
			if err := g.Acquire(ctx, 99); err != nil {
				t.Fatalf("解放後は通るはず: %v", err)
			}
		})
	}
}

func TestCapacityGate_TTLExpiryFreesSlot(t *testing.T) {
	ctx := context.Background()
	mr := miniredis.RunT(t)
	g := NewCapacityGate(redis.NewClient(&redis.Options{Addr: mr.Addr()}), 1, time.Minute)
	clock := time.Now()
	g.now = func() time.Time { return clock }
	if err := g.Acquire(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if err := g.Acquire(ctx, 2); !errors.Is(err, ErrCapacityFull) {
		t.Fatalf("満員のはず: %v", err)
	}
	clock = clock.Add(2 * time.Minute) // 返し忘れでも期限で空く
	if err := g.Acquire(ctx, 2); err != nil {
		t.Fatalf("期限切れ後は通るはず: %v", err)
	}
}

func TestCapacityGate_FailOpenAndUnlimited(t *testing.T) {
	ctx := context.Background()
	// Redis 不通は止めずに通す
	mr := miniredis.RunT(t)
	g := NewCapacityGate(redis.NewClient(&redis.Options{Addr: mr.Addr()}), 1, time.Hour)
	mr.Close()
	for id := uint(1); id <= 3; id++ {
		if err := g.Acquire(ctx, id); err != nil {
			t.Fatalf("Redis 不通時は通すはず: %v", err)
		}
	}
	// 上限 0 は無制限、nil ゲートも通す
	if err := NewCapacityGate(nil, 0, time.Hour).Acquire(ctx, 1); err != nil {
		t.Fatal(err)
	}
	var nilGate *CapacityGate
	if err := nilGate.Acquire(ctx, 1); err != nil {
		t.Fatal(err)
	}
	nilGate.Release(ctx, 1)
}

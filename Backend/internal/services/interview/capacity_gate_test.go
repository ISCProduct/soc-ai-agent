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
				if err := g.Acquire(ctx, id, 0); err != nil {
					t.Fatalf("%d本目は通るはず: %v", id, err)
				}
			}
			if err := g.Acquire(ctx, 99, 0); !errors.Is(err, ErrCapacityFull) {
				t.Fatalf("上限超過は ErrCapacityFull のはず: %v", err)
			}
			// 既に枠を持つセッションの再取得は枠を増やさず通る
			if err := g.Acquire(ctx, 2, 0); err != nil {
				t.Fatalf("再取得は通るはず: %v", err)
			}
			if n, _ := g.Active(ctx); n != limit {
				t.Fatalf("同時数=%d, want %d", n, limit)
			}
			// 返すと空く
			g.Release(ctx, 1, 0)
			if err := g.Acquire(ctx, 99, 0); err != nil {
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
	if err := g.Acquire(ctx, 1, 0); err != nil {
		t.Fatal(err)
	}
	if err := g.Acquire(ctx, 2, 0); !errors.Is(err, ErrCapacityFull) {
		t.Fatalf("満員のはず: %v", err)
	}
	clock = clock.Add(2 * time.Minute) // 返し忘れでも期限で空く
	if err := g.Acquire(ctx, 2, 0); err != nil {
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
		if err := g.Acquire(ctx, id, 0); err != nil {
			t.Fatalf("Redis 不通時は通すはず: %v", err)
		}
	}
	// 上限 0 は無制限、nil ゲートも通す
	if err := NewCapacityGate(nil, 0, time.Hour).Acquire(ctx, 1, 0); err != nil {
		t.Fatal(err)
	}
	var nilGate *CapacityGate
	if err := nilGate.Acquire(ctx, 1, 0); err != nil {
		t.Fatal(err)
	}
	nilGate.Release(ctx, 1, 0)
}

// 学校上限2・全体上限3 の挙動（Redis あり / なし の両方）。 (SOCAIAGENT-823)
func TestCapacityGate_OrgLimit(t *testing.T) {
	backends := map[string]func(t *testing.T) *redis.Client{
		"memory": func(*testing.T) *redis.Client { return nil },
		"redis": func(t *testing.T) *redis.Client {
			return redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
		},
	}
	type step struct {
		name    string
		do      func(g *CapacityGate) error // 取得なら結果の error を返す
		wantErr error
		active  int64 // 実行後の全体同時数
		orgA    int64 // 実行後の学校A(=10)の同時数
	}
	acq := func(id, org uint) func(g *CapacityGate) error {
		return func(g *CapacityGate) error { return g.Acquire(context.Background(), id, org) }
	}
	rel := func(id, org uint) func(g *CapacityGate) error {
		return func(g *CapacityGate) error { g.Release(context.Background(), id, org); return nil }
	}
	steps := []step{
		{"同校1本目", acq(1, 10), nil, 1, 1},
		{"同校2本目", acq(2, 10), nil, 2, 2},
		{"同校3本目は学校枠で拒否", acq(3, 10), ErrOrgCapacityFull, 2, 2},
		{"他校は通る", acq(4, 20), nil, 3, 2},
		{"全体4本目は全体枠で拒否", acq(5, 30), ErrCapacityFull, 3, 2},
		{"全体満員のとき学校Aの追加も全体で拒否（学校枠に取り残さない）", acq(6, 10), ErrCapacityFull, 3, 2},
		{"同じ面接の再取得は枠を増やさない", acq(1, 10), nil, 3, 2},
		{"解放後は同校も通る", rel(1, 10), nil, 2, 1},
		{"解放した分だけ同校3本目が通る", acq(7, 10), nil, 3, 2},
	}
	for name, mk := range backends {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			g := NewCapacityGate(mk(t), 3, time.Hour)
			g.SetOrgLimit(2)
			for _, s := range steps {
				err := s.do(g)
				if !errors.Is(err, s.wantErr) || (s.wantErr == ErrOrgCapacityFull) != errors.Is(err, ErrOrgCapacityFull) {
					t.Fatalf("%s: err=%v, want %v", s.name, err, s.wantErr)
				}
				if n, _ := g.Active(ctx); n != s.active {
					t.Fatalf("%s: 全体=%d, want %d", s.name, n, s.active)
				}
				orgs, _ := g.ActiveByOrg(ctx, 10)
				var gotA int64
				for _, o := range orgs {
					if o.OrganizationID == 10 {
						gotA = o.Active
					}
				}
				if gotA != s.orgA {
					t.Fatalf("%s: 学校A=%d, want %d", s.name, gotA, s.orgA)
				}
			}
		})
	}
}

// 所属なし(org=0)は全体枠のみ、学校上限0は学校単位で制限せず現在数は数える。
func TestCapacityGate_OrgNoneAndOrgUnlimited(t *testing.T) {
	ctx := context.Background()
	g := NewCapacityGate(nil, 3, time.Hour)
	g.SetOrgLimit(1)
	for id := uint(1); id <= 3; id++ {
		if err := g.Acquire(ctx, id, 0); err != nil {
			t.Fatalf("所属なしは学校枠なし: %v", err)
		}
	}
	g2 := NewCapacityGate(nil, 5, time.Hour) // 学校上限 0
	for id := uint(1); id <= 3; id++ {
		if err := g2.Acquire(ctx, id, 7); err != nil {
			t.Fatalf("学校上限0は制限しない: %v", err)
		}
	}
	orgs, _ := g2.ActiveByOrg(ctx, 5)
	if len(orgs) != 1 || orgs[0].OrganizationID != 7 || orgs[0].Active != 3 {
		t.Fatalf("学校別の現在数: %+v", orgs)
	}
}

// 期限切れ(返し忘れ)で学校枠も空く、上位N校に絞られる。
func TestCapacityGate_OrgTTLAndTopN(t *testing.T) {
	ctx := context.Background()
	g := NewCapacityGate(redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()}), 10, time.Minute)
	g.SetOrgLimit(1)
	clock := time.Now()
	g.now = func() time.Time { return clock }
	_ = g.Acquire(ctx, 1, 10)
	if err := g.Acquire(ctx, 2, 10); !errors.Is(err, ErrOrgCapacityFull) {
		t.Fatalf("学校満員のはず: %v", err)
	}
	clock = clock.Add(2 * time.Minute)
	if err := g.Acquire(ctx, 2, 10); err != nil {
		t.Fatalf("期限切れ後は学校枠も空く: %v", err)
	}
	_ = g.Acquire(ctx, 3, 11)
	_ = g.Acquire(ctx, 4, 12)
	orgs, _ := g.ActiveByOrg(ctx, 2)
	if len(orgs) != 2 {
		t.Fatalf("上位2校のはず: %+v", orgs)
	}
}

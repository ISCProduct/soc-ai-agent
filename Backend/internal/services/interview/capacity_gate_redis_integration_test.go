package interview

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"Backend/internal/infrastructure/redisx"

	"github.com/redis/go-redis/v9"
)

// 実 Redis での確認（SOCAIAGENT-823）。環境変数が無ければ Skip（CI は Redis なし）。
//
//	REDIS_INTEGRATION_URL=redis://localhost:56379/0
//	REDIS_INTEGRATION_DOCKER=<docker pause/unpause するコンテナ名>（任意）
func integrationGate(t *testing.T, limit, orgLimit int64, ttl time.Duration) (*CapacityGate, *redis.Client) {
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
	ctx := context.Background()
	rdb.Del(ctx, capacityKey, orgKey(1), orgKey(2))
	t.Cleanup(func() { rdb.Del(ctx, capacityKey, orgKey(1), orgKey(2)) })
	g := NewCapacityGate(rdb, limit, ttl)
	g.SetOrgLimit(orgLimit)
	return g, rdb
}

// 学校上限2・全体上限3。実 Redis の Lua（全体+学校を一括確認）の判定と解放。
func TestIntegration_CapacityGate_OrgAndGlobal(t *testing.T) {
	ctx := context.Background()
	g, rdb := integrationGate(t, 3, 2, time.Hour)

	mustOK := func(id, org uint) {
		t.Helper()
		if err := g.Acquire(ctx, id, org); err != nil {
			t.Fatalf("session %d org %d: %v", id, org, err)
		}
	}
	mustOK(1, 1)
	mustOK(2, 1)
	if err := g.Acquire(ctx, 3, 1); !errors.Is(err, ErrOrgCapacityFull) {
		t.Fatalf("学校満員は ErrOrgCapacityFull のはず: %v", err)
	}
	// 学校満員で弾かれたとき、全体枠が取り残されていない（Lua が両方見てから追加する）。
	if n := rdb.ZCard(ctx, capacityKey).Val(); n != 2 {
		t.Fatalf("全体の枠 = %d, want 2（取り残し）", n)
	}
	mustOK(4, 2) // 別の学校は全体が空いていれば通る（全体3）
	if err := g.Acquire(ctx, 5, 2); !errors.Is(err, ErrCapacityFull) || errors.Is(err, ErrOrgCapacityFull) {
		t.Fatalf("全体満員は ErrCapacityFull（学校ではない）のはず: %v", err)
	}
	if n := rdb.ZCard(ctx, orgKey(2)).Val(); n != 1 {
		t.Fatalf("学校2の枠 = %d, want 1（全体満員で取り残し）", n)
	}
	mustOK(1, 1) // 再取得は枠を増やさない
	if n := rdb.ZCard(ctx, capacityKey).Val(); n != 3 {
		t.Fatalf("再取得で枠が増えた: %d", n)
	}
	// 所属なし(org=0)は全体枠のみ。全体満員なので拒否。
	if err := g.Acquire(ctx, 6, 0); !errors.Is(err, ErrCapacityFull) {
		t.Fatalf("org=0 でも全体満員: %v", err)
	}
	g.Release(ctx, 1, 1)
	mustOK(3, 1)
	if got, _ := g.ActiveByOrg(ctx, 10); len(got) != 2 || got[0].OrganizationID != 1 || got[0].Active != 2 {
		t.Fatalf("ActiveByOrg = %+v", got)
	}
}

func TestIntegration_CapacityGate_TTLFreesSlot(t *testing.T) {
	ctx := context.Background()
	g, rdb := integrationGate(t, 1, 1, time.Second)
	if err := g.Acquire(ctx, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := g.Acquire(ctx, 2, 1); !errors.Is(err, ErrCapacityFull) {
		t.Fatalf("満員のはず: %v", err)
	}
	time.Sleep(1200 * time.Millisecond)
	// Acquire の掃除（ZREMRANGEBYSCORE）で期限切れの枠が空く。
	if err := g.Acquire(ctx, 2, 1); err != nil {
		t.Fatalf("ttl 経過後は空くはず: %v", err)
	}
	if n := rdb.ZCard(ctx, capacityKey).Val(); n != 1 {
		t.Fatalf("全体 = %d, want 1", n)
	}
	if n, _ := g.Active(ctx); n != 1 {
		t.Fatalf("Active = %d", n)
	}
}

func pauseCtl(t *testing.T, verb string) {
	t.Helper()
	if out, err := exec.Command("docker", verb, os.Getenv("REDIS_INTEGRATION_DOCKER")).CombinedOutput(); err != nil {
		t.Fatalf("docker %s: %v %s", verb, err, out)
	}
}

// Redis 停止中はメモリで判定を続け、復旧後は Redis に戻る。解放先が正しい（メモリ枠は Redis を減らさない）。
func TestIntegration_CapacityGate_PauseFallbackAndRecover(t *testing.T) {
	if os.Getenv("REDIS_INTEGRATION_DOCKER") == "" {
		t.Skip("REDIS_INTEGRATION_DOCKER 未設定")
	}
	ctx := context.Background()
	g, rdb := integrationGate(t, 3, 2, time.Hour)

	// 停止前: Redis に session 10(org1) を入れる。
	if err := g.Acquire(ctx, 10, 1); err != nil {
		t.Fatal(err)
	}

	pauseCtl(t, "pause")
	paused := true
	defer func() {
		if paused {
			pauseCtl(t, "unpause")
		}
	}()
	t0 := time.Now()
	// 停止中: メモリ判定。学校上限2・全体上限3 がメモリ側でも効く。
	if err := g.Acquire(ctx, 11, 1); err != nil {
		t.Fatalf("停止中 11: %v", err)
	}
	if err := g.Acquire(ctx, 12, 1); err != nil {
		t.Fatalf("停止中 12: %v", err)
	}
	if err := g.Acquire(ctx, 13, 1); !errors.Is(err, ErrOrgCapacityFull) {
		t.Fatalf("停止中も学校上限は効く: %v", err)
	}
	if d := time.Since(t0); d > 5*time.Second {
		t.Fatalf("Redis 停止中の判定が遅すぎる: %v", d)
	}
	t.Logf("停止中 3 回判定の所要 %v", time.Since(t0))

	pauseCtl(t, "unpause")
	paused = false
	time.Sleep(500 * time.Millisecond)

	// 復旧後: Redis に戻る。メモリの 11 を Release しても Redis の session 10 は減らない。
	g.Release(ctx, 11, 1)
	if n := rdb.ZCard(ctx, capacityKey).Val(); n < 1 {
		t.Fatalf("メモリ枠の Release で Redis 側の枠が消えた: %d", n)
	}
	if rdb.ZScore(ctx, capacityKey, "10").Err() != nil {
		t.Fatal("Redis の session 10 が消えた（解放先が誤っている）")
	}
	// 復旧後に取った枠は Redis に入る。
	if err := g.Acquire(ctx, 20, 2); err != nil {
		t.Fatal(err)
	}
	if rdb.ZScore(ctx, capacityKey, "20").Err() != nil {
		t.Fatal("復旧後の枠が Redis に入っていない（メモリのまま）")
	}
	g.Release(ctx, 20, 2)
	if err := rdb.ZScore(ctx, capacityKey, "20").Err(); !errors.Is(err, redis.Nil) {
		t.Fatalf("Release で Redis から消えていない: %v", err)
	}
}

// 停止中にメモリで取った枠を、復旧後に同じ session が再取得（延長）→ 終了したとき、Redis 側に枠が残らないこと。
func TestIntegration_CapacityGate_ReacquireAfterRecoverThenRelease(t *testing.T) {
	if os.Getenv("REDIS_INTEGRATION_DOCKER") == "" {
		t.Skip("REDIS_INTEGRATION_DOCKER 未設定")
	}
	ctx := context.Background()
	g, rdb := integrationGate(t, 3, 2, time.Hour)

	pauseCtl(t, "pause")
	paused := true
	defer func() {
		if paused {
			pauseCtl(t, "unpause")
		}
	}()
	if err := g.Acquire(ctx, 30, 1); err != nil { // メモリで取る
		t.Fatal(err)
	}
	pauseCtl(t, "unpause")
	paused = false
	time.Sleep(500 * time.Millisecond)
	// 復旧後、同じ session を再取得 → Redis に入る。
	if err := g.Acquire(ctx, 30, 1); err != nil {
		t.Fatal(err)
	}
	g.Release(ctx, 30, 1)
	if err := rdb.ZScore(ctx, capacityKey, "30").Err(); !errors.Is(err, redis.Nil) {
		t.Fatalf("終了後も Redis に枠が残っている（ttl まで同時数を食う）: %v", err)
	}
}

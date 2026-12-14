package costs

import (
	"sync"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func useAlertRedis(t *testing.T, rdb *redis.Client) {
	t.Helper()
	prev := alertRedis.Load()
	UseRedisForAlerts(rdb)
	t.Cleanup(func() { UseRedisForAlerts(prev) })
}

// 2 タスク・デプロイ後（＝別のプロセス）でも、共有 Redis があれば同じ月の通知は 1 回（SOCAIAGENT-965）。
func TestMonthlyAlertDedup_Redisがあれば別のプロセスでも月1回(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	useAlertRedis(t, rdb)

	taskA := &monthlyAlertDedup{kind: alertKindOpenAICost}
	taskB := &monthlyAlertDedup{kind: alertKindOpenAICost}
	if !taskA.claim("2026-12") {
		t.Fatal("最初のタスクは通知すべき")
	}
	if taskB.claim("2026-12") {
		t.Error("別のタスクが同じ月にまた通知する")
	}
	// デプロイ後の新しいプロセス
	redeployed := &monthlyAlertDedup{kind: alertKindOpenAICost}
	if redeployed.claim("2026-12") {
		t.Error("デプロイ後に同じ月にまた通知する")
	}
	if taskA.claim("2026-12") {
		t.Error("同じタスクが同じ月にまた通知する")
	}
	// 月が変われば通知する。種別が違えば別に数える。
	if !taskB.claim("2027-01") {
		t.Error("翌月の通知が出ない")
	}
	if !(&monthlyAlertDedup{kind: alertKindRealtime}).claim("2026-12") {
		t.Error("別の種別の通知まで止めている")
	}
	if ttl := mr.TTL("alert:openai_cost:2026-12"); ttl <= 0 {
		t.Errorf("通知済みの印に期限が付いていない: ttl=%v", ttl)
	}
}

// 同時に判定しても、通知するのは 1 つだけ。
func TestMonthlyAlertDedup_同時に判定しても1回(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	useAlertRedis(t, rdb)

	var wg sync.WaitGroup
	var mu sync.Mutex
	sent := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if (&monthlyAlertDedup{kind: alertKindInterview}).claim("2026-12") {
				mu.Lock()
				sent++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if sent != 1 {
		t.Errorf("通知した数 = %d, want 1", sent)
	}
}

// Redis が無い環境は今の判定のまま（プロセスごとに月1回）。
func TestMonthlyAlertDedup_Redisが無ければプロセス内で判定(t *testing.T) {
	useAlertRedis(t, nil)

	d := &monthlyAlertDedup{kind: alertKindCompanySearch}
	if !d.claim("2026-12") {
		t.Fatal("最初は通知すべき")
	}
	if d.claim("2026-12") {
		t.Error("同じ月にまた通知する")
	}
	if !d.claim("2027-01") {
		t.Error("翌月の通知が出ない")
	}
}

// Redis が止まっていても通知は落とさない（プロセス内の判定に戻る）。
func TestMonthlyAlertDedup_Redisが使えなければプロセス内で判定(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = rdb.Close() })
	useAlertRedis(t, rdb)
	mr.Close()

	d := &monthlyAlertDedup{kind: alertKindRealtime}
	if !d.claim("2026-12") {
		t.Fatal("Redis が使えないときは通知すべき")
	}
	if d.claim("2026-12") {
		t.Error("同じプロセスで同じ月にまた通知する")
	}
}

// サービスの通知も、共有 Redis で月1回になる（2 タスクを別のサービスで表す）。
func TestAPICostService_2タスクでも月1回通知(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	useAlertRedis(t, rdb)

	t.Setenv("OPENAI_COST_ALERT_SLACK_WEBHOOK_URL", "")
	t.Setenv("OPENAI_COST_ALERT_DISCORD_WEBHOOK_URL", "")
	t.Setenv("REALTIME_ALERT_SLACK_WEBHOOK_URL", "")
	taskA := NewAPICostService(nil)
	taskA.SetAlertHooksForTest(40, nil, nil)
	taskB := NewAPICostService(nil)
	taskB.SetAlertHooksForTest(40, nil, nil)
	over := 41.0
	if !taskA.NotifyIfMonthCostExceeded(over, "2026-12") {
		t.Fatal("最初のタスクは通知すべき")
	}
	if taskB.NotifyIfMonthCostExceeded(over, "2026-12") {
		t.Error("別のタスクが同じ月にまた通知する")
	}
}

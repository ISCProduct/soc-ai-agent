package costs

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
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

// 送信先がすべて失敗したら印を外し、次の判定で（別のタスク・デプロイ後のプロセスでも）もう一度送る。
// 1 つでも届けば印は残し、同じ月にはもう送らない（SOCAIAGENT-965 のレビュー指摘）。
func TestAPICostService_送信に失敗したら次の判定で別のタスクが送る(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	useAlertRedis(t, rdb)

	fail := func(string) error { return errors.New("webhook 503") }
	var delivered atomic.Int32
	ok := func(string) error { delivered.Add(1); return nil }
	over := 41.0

	taskA := NewAPICostService(nil)
	taskA.SetAlertHooksForTest(40, fail, fail)
	if taskA.NotifyIfMonthCostExceeded(over, "2026-12") {
		t.Error("1 つも届いていないのに、通知したことにしている")
	}
	if mr.Exists("alert:openai_cost:2026-12") {
		t.Error("送信に失敗したのに、通知済みの印が残っている")
	}
	// 失敗した同じタスクも、次の判定でもう一度送ろうとする
	if taskA.NotifyIfMonthCostExceeded(over, "2026-12") {
		t.Error("まだ失敗する送信先なのに、通知したことにしている")
	}

	// デプロイ後の新しいプロセス（送信先が戻っている）が送る
	redeployed := NewAPICostService(nil)
	redeployed.SetAlertHooksForTest(40, ok, ok)
	if !redeployed.NotifyIfMonthCostExceeded(over, "2026-12") {
		t.Fatal("前の送信が失敗したのに、次のプロセスが送らない")
	}
	if delivered.Load() != 2 {
		t.Errorf("届いた数 = %d, want 2（Slack と Discord）", delivered.Load())
	}
	// 届いたあとは、ほかのタスクは送らない
	taskB := NewAPICostService(nil)
	taskB.SetAlertHooksForTest(40, ok, ok)
	if taskB.NotifyIfMonthCostExceeded(over, "2026-12") {
		t.Error("届いたあとに、別のタスクがまた通知する")
	}
}

func TestAPICostService_一部でも届けば印は残す(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	useAlertRedis(t, rdb)

	taskA := NewAPICostService(nil)
	taskA.SetAlertHooksForTest(40, func(string) error { return errors.New("slack 500") }, func(string) error { return nil })
	if !taskA.NotifyIfMonthCostExceeded(41, "2026-12") {
		t.Fatal("Discord には届いたので、通知したことにすべき")
	}
	taskB := NewAPICostService(nil)
	taskB.SetAlertHooksForTest(40, func(string) error { return nil }, func(string) error { return nil })
	if taskB.NotifyIfMonthCostExceeded(41, "2026-12") {
		t.Error("一部が届いたあとに、別のタスクがまた通知する")
	}
}

// 面接の予算通知も、送れなかったら次の判定でもう一度送る。
func TestInterviewBudget_送信に失敗したら次の判定でもう一度送る(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	useAlertRedis(t, rdb)
	t.Setenv("INTERVIEW_MONTHLY_LIMIT", "10")

	calls := 0
	failFirst := func(InterviewBudgetStatus) error {
		calls++
		if calls == 1 {
			return errors.New("discord 502")
		}
		return nil
	}
	svc := NewInterviewBudgetService(&stubCounter{count: 100}, failFirst)
	for range 4 {
		_ = svc.AllowStart()
	}
	if calls != 2 {
		t.Errorf("送信を試みた数 = %d, want 2（失敗した 1 回目と、届いた 2 回目）", calls)
	}
	other := NewInterviewBudgetService(&stubCounter{count: 100}, failFirst)
	_ = other.AllowStart()
	if calls != 2 {
		t.Errorf("届いたあとに、別のタスクがまた通知する（calls=%d）", calls)
	}
}

// 企業検索の予算通知: 実際の webhook（テスト用の HTTP サーバー）が 5xx を返したら、次の判定で送り直す。
func TestCompanySearchBudget_webhookが失敗したら次の判定で送り直す(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	useAlertRedis(t, rdb)

	var hits atomic.Int32
	var failing atomic.Bool
	failing.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		if failing.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("COMPANY_SEARCH_ALERT_SLACK_WEBHOOK_URL", srv.URL)
	t.Setenv("COMPANY_SEARCH_ALERT_DISCORD_WEBHOOK_URL", "")
	t.Setenv("OPENAI_COST_ALERT_DISCORD_WEBHOOK_URL", "")

	status := CompanySearchBudgetStatus{Month: "2026-12", Count: 90}
	newTask := func() *CompanySearchBudgetService {
		return &CompanySearchBudgetService{limit: 100, alertThreshold: 80, alerts: monthlyAlertDedup{kind: alertKindCompanySearch}}
	}
	newTask().notifyIfNeeded(status)
	if hits.Load() != 1 {
		t.Fatalf("webhook への送信 = %d, want 1", hits.Load())
	}
	failing.Store(false)
	newTask().notifyIfNeeded(status) // 別のタスク
	if hits.Load() != 2 {
		t.Fatalf("失敗のあと、別のタスクが送り直していない（送信 = %d）", hits.Load())
	}
	newTask().notifyIfNeeded(status)
	if hits.Load() != 2 {
		t.Errorf("届いたあとに、また送っている（送信 = %d）", hits.Load())
	}
}

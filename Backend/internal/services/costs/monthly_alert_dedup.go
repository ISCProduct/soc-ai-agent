package costs

import (
	"context"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

// 月次アラートを、種別ごと・月ごとに1回にする（SOCAIAGENT-965）。
//
// 以前は「今月は通知済み」をプロセス内のメモリだけで見ていたため、タスクが2つあるとタスクごとに、
// デプロイのたびにまた通知されていた。共有 Redis があれば alert:<種別>:<YYYY-MM> を SETNX し、
// 最初に置けたプロセスだけが通知する。Redis が無い・その場で使えないときは、今までどおりプロセス内で判定する
// （通知が重なることはあっても、落とすことはない側に倒す）。
// 送信先がすべて失敗したときは印を外し（release）、次の判定でこのプロセスかほかのタスクがもう一度送る。

const (
	alertKindOpenAICost    = "openai_cost"
	alertKindRealtime      = "realtime_cost"
	alertKindCompanySearch = "company_search_budget"
	alertKindInterview     = "interview_budget"

	// alertKeyTTL は通知済みの印を残す期間。月が変わったあとも少し残し、月末・月初の時計のずれで二重にならないようにする。
	alertKeyTTL = 40 * 24 * time.Hour
	// alertRedisTimeout は Redis に聞くときの待ち時間の上限。通知の判定で処理を止めない。
	alertRedisTimeout = 500 * time.Millisecond
)

var alertRedis atomic.Pointer[redis.Client]

// UseRedisForAlerts は月次アラートの重複判定に共有 Redis を使う。nil なら使わない（プロセス内の判定だけ）。
// cmd/server の起動時に、レート制限などと同じクライアントを渡す。
func UseRedisForAlerts(rdb *redis.Client) {
	alertRedis.Store(rdb)
}

// monthlyAlertDedup は1つの種別の月次アラートの重複判定。サービスの構造体に値で持たせる。
// kind が空（構造体を直接組み立てたテストなど）のときは Redis を使わず、プロセス内だけで判定する。
type monthlyAlertDedup struct {
	kind string
	mu   sync.Mutex
	last string // このプロセスで判定を終えた月（"2006-01"）
}

// claim は month の通知をこのプロセスが出すべきなら true を返し、出したことにする。
// 同じプロセスでは、同じ月の2回目以降は Redis に聞かずに false を返す。
func (d *monthlyAlertDedup) claim(month string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.last == month {
		return false
	}
	if rdb := alertRedis.Load(); rdb != nil && d.kind != "" {
		ctx, cancel := context.WithTimeout(context.Background(), alertRedisTimeout)
		ok, err := rdb.SetNX(ctx, "alert:"+d.kind+":"+month, time.Now().UTC().Format(time.RFC3339), alertKeyTTL).Result()
		cancel()
		if err == nil {
			// 置けなかった（ほかのタスク・前のデプロイが通知済み）ときも、この月はもう聞かない
			d.last = month
			return ok
		}
		log.Printf("[CostAlert] 通知済みかを Redis で確かめられないため、このプロセスの判定で通知する kind=%s: %v", d.kind, err)
	}
	d.last = month
	return true
}

// release は claim で置いた month の印を外す。通知先への送信がすべて失敗したときに呼び、
// 次の判定で（このプロセスでも、ほかのタスクでも）もう一度送れるようにする。
func (d *monthlyAlertDedup) release(month string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.last == month {
		d.last = ""
	}
	if rdb := alertRedis.Load(); rdb != nil && d.kind != "" {
		ctx, cancel := context.WithTimeout(context.Background(), alertRedisTimeout)
		defer cancel()
		if err := rdb.Del(ctx, "alert:"+d.kind+":"+month).Err(); err != nil {
			log.Printf("[CostAlert] 送信に失敗した通知の印を Redis から外せませんでした kind=%s: %v", d.kind, err)
		}
	}
}

// alertDelivery は1回の通知で、送信を試みた数と成功した数を数える。
type alertDelivery struct {
	attempted int
	succeeded int
}

// record は1つの送信先の結果を記録する。
func (r *alertDelivery) record(err error) {
	r.attempted++
	if err == nil {
		r.succeeded++
	}
}

// allFailed は送信を試みた先がありながら、1つも届かなかったときに true。
// 送信先が1つも設定されていない（ログだけ）ときは false にする。外すと判定のたびにログが出続けるため。
func (r alertDelivery) allFailed() bool {
	return r.attempted > 0 && r.succeeded == 0
}

package interview

import (
	"context"
	"errors"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// ErrCapacityFull は同時に行える面接の上限に達していて、新しい面接を始められないとき。
var ErrCapacityFull = errors.New("interview capacity is full")

const capacityKey = "interview:active_sessions"

// acquireScript は「期限切れの掃除 → 既存なら延長 → 空きがあれば追加」を1回で行う（複数タスクでも数えが一致する）。
// 戻り値: {1: 入れた/0: 満員, 現在の同時数}
var acquireScript = redis.NewScript(`
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', ARGV[1])
local exists = redis.call('ZSCORE', KEYS[1], ARGV[3])
if exists == false and redis.call('ZCARD', KEYS[1]) >= tonumber(ARGV[4]) then
  return {0, redis.call('ZCARD', KEYS[1])}
end
redis.call('ZADD', KEYS[1], ARGV[2], ARGV[3])
return {1, redis.call('ZCARD', KEYS[1])}
`)

// CapacityGate は面接（Realtime / Turn のどちらも）の全体同時数を制限する (SOCAIAGENT-823)。
// 面接開始（/start）で枠を取り、終了（/finish）で返す。返し忘れても ttl で枠は空く。
// Redis が使えないときは、止めずに通す（fail-open）。完全停止よりは上限超過のほうがましという判断。
//
// ponytail: 全体のみ。学校単位の上限は学校ヒアリング後に key を分けて足す。
// Redis が無い構成ではタスクごとのメモリで数える（複数タスクだと上限は台数倍になる）。
type CapacityGate struct {
	rdb   *redis.Client
	limit int64 // <=0 は無制限
	ttl   time.Duration
	now   func() time.Time

	mu  sync.Mutex
	mem map[uint]time.Time // sessionID -> 期限
}

func NewCapacityGate(rdb *redis.Client, limit int64, ttl time.Duration) *CapacityGate {
	return &CapacityGate{rdb: rdb, limit: limit, ttl: ttl, now: time.Now, mem: map[uint]time.Time{}}
}

// Limit は設定上限（<=0 は無制限）。
func (g *CapacityGate) Limit() int64 { return g.limit }

// Acquire は枠を取る。満員なら ErrCapacityFull。同じ sessionID の再取得は枠を増やさず期限だけ延ばす。
func (g *CapacityGate) Acquire(ctx context.Context, sessionID uint) error {
	if g == nil || g.limit <= 0 {
		return nil
	}
	if g.rdb == nil {
		return g.acquireMem(sessionID)
	}
	now := g.now()
	res, err := acquireScript.Run(ctx, g.rdb, []string{capacityKey},
		now.UnixMilli(), now.Add(g.ttl).UnixMilli(), sessionID, g.limit).Int64Slice()
	if err != nil || len(res) != 2 {
		log.Printf("[Interview] capacity gate: Redis 失敗のため制限せず通す: %v", err)
		return nil
	}
	if res[0] == 0 {
		return ErrCapacityFull
	}
	return nil
}

func (g *CapacityGate) acquireMem(sessionID uint) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneMemLocked()
	if _, ok := g.mem[sessionID]; !ok && int64(len(g.mem)) >= g.limit {
		return ErrCapacityFull
	}
	g.mem[sessionID] = g.now().Add(g.ttl)
	return nil
}

func (g *CapacityGate) pruneMemLocked() {
	now := g.now()
	for id, exp := range g.mem {
		if !exp.After(now) {
			delete(g.mem, id)
		}
	}
}

// Release は枠を返す。失敗しても ttl で空くのでログだけ。
func (g *CapacityGate) Release(ctx context.Context, sessionID uint) {
	if g == nil {
		return
	}
	if g.rdb == nil {
		g.mu.Lock()
		delete(g.mem, sessionID)
		g.mu.Unlock()
		return
	}
	if err := g.rdb.ZRem(ctx, capacityKey, sessionID).Err(); err != nil {
		log.Printf("[Interview] capacity gate release 失敗(ttl で解放): %v", err)
	}
}

// Active は現在の同時数（管理画面用）。
func (g *CapacityGate) Active(ctx context.Context) (int64, error) {
	if g == nil {
		return 0, nil
	}
	if g.rdb == nil {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.pruneMemLocked()
		return int64(len(g.mem)), nil
	}
	now := g.now().UnixMilli()
	if err := g.rdb.ZRemRangeByScore(ctx, capacityKey, "-inf", strconv.FormatInt(now, 10)).Err(); err != nil {
		return 0, err
	}
	return g.rdb.ZCard(ctx, capacityKey).Result()
}

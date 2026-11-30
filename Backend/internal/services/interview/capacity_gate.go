package interview

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// ErrCapacityFull は同時に行える面接の上限に達していて、新しい面接を始められないとき。
var ErrCapacityFull = errors.New("interview capacity is full")

// ErrOrgCapacityFull は学校（組織）単位の上限で満員のとき。errors.Is(err, ErrCapacityFull) も真になる。
var ErrOrgCapacityFull = fmt.Errorf("%w (organization)", ErrCapacityFull)

const (
	capacityKey    = "interview:active_sessions"
	orgKeyPrefix   = capacityKey + ":org:"
	scanBatchCount = 200
)

// acquireScript は「期限切れの掃除 → 既存なら延長 → 空きがあれば追加」を全体・学校の両方まとめて1回で行う。
// 両方の空きを見てから追加するので、片方だけ枠が残る（取り残し）ことがない。複数タスクでも数えが一致する。
// KEYS[1]=全体, KEYS[2]=学校（所属なしは無し）。ARGV: now, 期限, member, 全体上限, 学校上限（<=0 は無制限）
// 戻り値: 0=入れた, 1=全体が満員, 2=学校が満員
var acquireScript = redis.NewScript(`
local hasOrg = #KEYS >= 2
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', ARGV[1])
if hasOrg then redis.call('ZREMRANGEBYSCORE', KEYS[2], '-inf', ARGV[1]) end
local gLimit = tonumber(ARGV[4])
local oLimit = tonumber(ARGV[5])
if redis.call('ZSCORE', KEYS[1], ARGV[3]) == false and gLimit > 0 and redis.call('ZCARD', KEYS[1]) >= gLimit then
  return 1
end
if hasOrg and oLimit > 0 and redis.call('ZSCORE', KEYS[2], ARGV[3]) == false and redis.call('ZCARD', KEYS[2]) >= oLimit then
  return 2
end
redis.call('ZADD', KEYS[1], ARGV[2], ARGV[3])
if hasOrg then redis.call('ZADD', KEYS[2], ARGV[2], ARGV[3]) end
return 0
`)

// CapacityGate は面接（Realtime / Turn のどちらも）の同時数を全体と学校単位で制限する (SOCAIAGENT-823)。
// 面接開始（/start）で枠を取り、終了（/finish）で返す。返し忘れても ttl で枠は空く。
// Redis が使えないときは、止めずに通す（fail-open）。完全停止よりは上限超過のほうがましという判断。
// 学校の上限（orgLimit）は 1 校が全体枠を食い尽くさないためのもの。0 以下は学校単位では制限しない（現在数は数える）。
// Redis が無い構成ではタスクごとのメモリで数える（複数タスクだと上限は台数倍になる）。
type CapacityGate struct {
	rdb      *redis.Client
	limit    int64 // <=0 は無制限
	orgLimit int64 // <=0 は学校単位では無制限
	ttl      time.Duration
	now      func() time.Time

	mu  sync.Mutex
	mem map[uint]memSlot // sessionID -> 枠
}

type memSlot struct {
	exp time.Time
	org uint
}

// OrgActive は学校ごとの現在の同時数。
type OrgActive struct {
	OrganizationID uint
	Active         int64
}

func NewCapacityGate(rdb *redis.Client, limit int64, ttl time.Duration) *CapacityGate {
	return &CapacityGate{rdb: rdb, limit: limit, ttl: ttl, now: time.Now, mem: map[uint]memSlot{}}
}

// SetOrgLimit は学校単位の同時数の上限を設定する（<=0 は学校単位では制限しない）。
func (g *CapacityGate) SetOrgLimit(n int64) { g.orgLimit = n }

// Limit は設定上限（<=0 は無制限）。
func (g *CapacityGate) Limit() int64 { return g.limit }

// OrgLimit は学校単位の上限（<=0 は無制限）。
func (g *CapacityGate) OrgLimit() int64 { return g.orgLimit }

func orgKey(orgID uint) string { return orgKeyPrefix + strconv.FormatUint(uint64(orgID), 10) }

// Acquire は枠を取る。全体が満員なら ErrCapacityFull、学校が満員なら ErrOrgCapacityFull。
// 同じ sessionID の再取得は枠を増やさず期限だけ延ばす。orgID=0（所属なし）は全体枠のみ。
func (g *CapacityGate) Acquire(ctx context.Context, sessionID, orgID uint) error {
	if g == nil || (g.limit <= 0 && g.orgLimit <= 0) {
		return nil
	}
	if g.rdb == nil {
		return g.acquireMem(sessionID, orgID)
	}
	keys := []string{capacityKey}
	if orgID != 0 {
		keys = append(keys, orgKey(orgID))
	}
	now := g.now()
	code, err := acquireScript.Run(ctx, g.rdb, keys,
		now.UnixMilli(), now.Add(g.ttl).UnixMilli(), sessionID, g.limit, g.orgLimit).Int64()
	if err != nil {
		log.Printf("[Interview] capacity gate: Redis 失敗のため制限せず通す: %v", err)
		return nil
	}
	return capacityResult(code)
}

func capacityResult(code int64) error {
	switch code {
	case 1:
		return ErrCapacityFull
	case 2:
		return ErrOrgCapacityFull
	}
	return nil
}

func (g *CapacityGate) acquireMem(sessionID, orgID uint) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneMemLocked()
	if _, ok := g.mem[sessionID]; !ok {
		if g.limit > 0 && int64(len(g.mem)) >= g.limit {
			return ErrCapacityFull
		}
		if g.orgLimit > 0 && orgID != 0 && g.countOrgMemLocked(orgID) >= g.orgLimit {
			return ErrOrgCapacityFull
		}
	}
	g.mem[sessionID] = memSlot{exp: g.now().Add(g.ttl), org: orgID}
	return nil
}

func (g *CapacityGate) countOrgMemLocked(orgID uint) int64 {
	var n int64
	for _, sl := range g.mem {
		if sl.org == orgID {
			n++
		}
	}
	return n
}

func (g *CapacityGate) pruneMemLocked() {
	now := g.now()
	for id, sl := range g.mem {
		if !sl.exp.After(now) {
			delete(g.mem, id)
		}
	}
}

// Release は全体・学校の枠を返す。失敗しても ttl で空くのでログだけ。
func (g *CapacityGate) Release(ctx context.Context, sessionID, orgID uint) {
	if g == nil {
		return
	}
	if g.rdb == nil {
		g.mu.Lock()
		delete(g.mem, sessionID)
		g.mu.Unlock()
		return
	}
	pipe := g.rdb.Pipeline()
	pipe.ZRem(ctx, capacityKey, sessionID)
	if orgID != 0 {
		pipe.ZRem(ctx, orgKey(orgID), sessionID)
	}
	if _, err := pipe.Exec(ctx); err != nil {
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

// ActiveByOrg は学校ごとの現在の同時数を多い順に上位 n 校返す（管理画面用。0 の学校は含めない）。
func (g *CapacityGate) ActiveByOrg(ctx context.Context, n int) ([]OrgActive, error) {
	if g == nil {
		return nil, nil
	}
	var out []OrgActive
	if g.rdb == nil {
		g.mu.Lock()
		g.pruneMemLocked()
		counts := map[uint]int64{}
		for _, sl := range g.mem {
			if sl.org != 0 {
				counts[sl.org]++
			}
		}
		g.mu.Unlock()
		for id, c := range counts {
			out = append(out, OrgActive{id, c})
		}
	} else {
		now := strconv.FormatInt(g.now().UnixMilli(), 10)
		var cursor uint64
		for {
			keys, next, err := g.rdb.Scan(ctx, cursor, orgKeyPrefix+"*", scanBatchCount).Result()
			if err != nil {
				return nil, err
			}
			for _, k := range keys {
				id, perr := strconv.ParseUint(strings.TrimPrefix(k, orgKeyPrefix), 10, 64)
				if perr != nil {
					continue
				}
				if err := g.rdb.ZRemRangeByScore(ctx, k, "-inf", now).Err(); err != nil {
					return nil, err
				}
				c, err := g.rdb.ZCard(ctx, k).Result()
				if err != nil {
					return nil, err
				}
				if c > 0 {
					out = append(out, OrgActive{uint(id), c})
				}
			}
			if cursor = next; cursor == 0 {
				break
			}
		}
	}
	slices.SortFunc(out, func(a, b OrgActive) int {
		if a.Active != b.Active {
			return int(b.Active - a.Active)
		}
		return int(a.OrganizationID) - int(b.OrganizationID)
	})
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out, nil
}

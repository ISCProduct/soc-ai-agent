package middleware

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// sliding window を原子的に判定する Lua スクリプト（#617）
var redisRateLimitScript = redis.NewScript(`
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', ARGV[1])
local n = redis.call('ZCARD', KEYS[1])
if n >= tonumber(ARGV[2]) then
  return 0
end
redis.call('ZADD', KEYS[1], ARGV[3], ARGV[4])
redis.call('EXPIRE', KEYS[1], ARGV[5])
return 1
`)

// RedisRateLimiter は Redis ZSET によるスライディングウィンドウ制限（#617）。
type RedisRateLimiter struct {
	client  *redis.Client
	prefix  string
	window  time.Duration
	maxReqs int
	// fallback は Redis 障害時の代替（任意）。nil ならフェイルオープン。
	fallback KeyRateLimiter
}

// NewRedisRateLimiter は Redis ベースの KeyRateLimiter を生成する。
func NewRedisRateLimiter(client *redis.Client, prefix string, window time.Duration, maxReqs int) *RedisRateLimiter {
	return &RedisRateLimiter{
		client:  client,
		prefix:  prefix,
		window:  window,
		maxReqs: maxReqs,
		// 起動時に Redis が不通でもクライアントは返る（復旧後に自動で使う）ので、不通中は同じ窓・上限のメモリで判定する。

		fallback: NewRateLimiter(window, maxReqs),
	}
}

// Allow はキーに対するリクエストを記録し、制限内なら true を返す。
// Redis 障害時は fallback があればそれで判定し、無ければフェイルオープン（true）。
func (rl *RedisRateLimiter) Allow(key string) bool {
	if rl == nil || rl.client == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	now := time.Now()
	redisKey := fmt.Sprintf("ratelimit:%s:%s", rl.prefix, key)
	cutoff := strconv.FormatInt(now.Add(-rl.window).UnixNano(), 10)
	score := strconv.FormatInt(now.UnixNano(), 10)
	// 複数インスタンスが同一ナノ秒に打っても ZADD が上書きされないよう乱数を足す。
	member := score + "-" + strconv.FormatUint(rand.Uint64(), 36)
	expireSec := int64(rl.window.Seconds()) + 60

	res, err := redisRateLimitScript.Run(ctx, rl.client, []string{redisKey},
		cutoff, rl.maxReqs, score, member, expireSec,
	).Int()
	if err != nil {
		if rl.fallback != nil {
			return rl.fallback.Allow(key)
		}
		return true
	}
	return res == 1
}

// UseRedisRateLimiters はインメモリのグローバル制限器を、同じ窓・上限の共有 Redis 版へ差し替える（SOCAIAGENT-822）。
// 複数タスクでも上限が二重にならない。Redis 障害時は元のインメモリ制限器で判定する（制限を外さない）。
// 上限値は元の制限器から引き継ぐので、ここで値を持たない。rdb が nil（REDIS_URL 未設定）なら何もしない。
func UseRedisRateLimiters(rdb *redis.Client) {
	if rdb == nil {
		return
	}
	for prefix, target := range map[string]*KeyRateLimiter{
		"login":                  &LoginRateLimiter,
		"auth_token":             &AuthTokenRateLimiter,
		"password_reset":         &PasswordResetRateLimiter,
		"verification_resend_ip": &VerificationResendRateLimiter,
		"verification_resend_em": &VerificationResendEmailRateLimiter,
		"guest_create":           &GuestCreateRateLimiter,
		"registration_ip":        &RegistrationRequestRateLimiter,
		"registration_email":     &RegistrationRequestEmailRateLimiter,
		"guest_ai":               &GuestAIRateLimiter,
		"authed_ai":              &AuthenticatedAIRateLimiter,
		"guest_ai_global":        &GuestAIGlobalRateLimiter,
		"correlation_map":        &CorrelationMapRateLimiter,
		"company_entry":          &CompanyEntryRateLimiter,
		"contact":                &ContactRateLimiter,
		"contact_global":         &ContactGlobalRateLimiter,
		"integration":            &IntegrationRateLimiter,
	} {
		if mem, ok := (*target).(*RateLimiter); ok {
			r := NewRedisRateLimiter(rdb, prefix, mem.window, mem.maxReqs)
			r.fallback = mem
			*target = r
		}
	}
}

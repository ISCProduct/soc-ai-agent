package redisx

import (
	"context"
	"log"
	"os"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// NewFromEnv は REDIS_URL からクライアントを生成する。未設定なら nil。
func NewFromEnv() *redis.Client {
	url := strings.TrimSpace(os.Getenv("REDIS_URL"))
	if url == "" {
		log.Printf("[redis] REDIS_URL 未設定のためインメモリフォールバックを使用します")
		return nil
	}
	opt, err := ParseOptions(url)
	if err != nil {
		log.Printf("[redis] REDIS_URL のパースに失敗したためインメモリフォールバック: %v", err)
		return nil
	}
	client := redis.NewClient(opt)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		log.Printf("[redis] ping 失敗のためインメモリフォールバック: %v", err)
		_ = client.Close()
		return nil
	}
	log.Printf("[redis] connected (%s)", redactRedisURL(url))
	return client
}

// ParseOptions は REDIS_URL 形式の文字列から go-redis のオプションを作る。
// ContextTimeoutEnabled を有効にして、呼び出し側の ctx 期限（レート制限の 500ms 等）を実際に効かせる。
// 無効のままだと Redis が応答しない（停止・ハング）とき ReadTimeout+再試行で1回5秒ほど塞がり、フォールバックが遅れる。
func ParseOptions(url string) (*redis.Options, error) {
	opt, err := redis.ParseURL(url)
	if err != nil {
		return nil, err
	}
	opt.ContextTimeoutEnabled = true
	// 接続拒否（Redis 停止・ポート閉鎖）では、既定の dial 5 回再試行（100ms 間隔）で呼び出しごとに ctx 期限
	// いっぱい（500ms）塞がり、全リクエストが遅くなる。1 回で諦めてすぐメモリ判定へ落とす。
	opt.DialerRetries = 1
	opt.MaxRetries = 1
	return opt, nil
}

func redactRedisURL(url string) string {
	// redis://:password@host:6379/0 → redis://***@host:6379/0
	if i := strings.Index(url, "@"); i >= 0 {
		schemeEnd := strings.Index(url, "://")
		if schemeEnd >= 0 {
			return url[:schemeEnd+3] + "***" + url[i:]
		}
	}
	return url
}

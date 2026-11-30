package redisx

import (
	"bytes"
	"context"
	"log"
	"os"
	"strings"
	"testing"
	"time"
)

// 起動時に Redis が落ちている（接続拒否）場合、NewFromEnv は短時間で戻り、インメモリへ落ちるログを残す。
// クライアントを返すか nil かは実装による（#820 以降は復旧後に自動で使えるようクライアントを返す）ので、
// 返った場合は Ping が失敗する（=呼び出し側がメモリへ落ちる）ことだけを確かめる。
func TestNewFromEnv_ConnectionRefused_ReturnsFast(t *testing.T) {
	t.Setenv("REDIS_URL", "redis://127.0.0.1:1/0")
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	t0 := time.Now()
	c := NewFromEnv()
	if c != nil {
		defer c.Close()
		if err := c.Ping(context.Background()).Err(); err == nil {
			t.Fatal("Redis 不通なのに Ping が成功した")
		}
	}
	if d := time.Since(t0); d > 2*time.Second {
		t.Fatalf("起動時の Redis 不通で %v ブロックした", d)
	}
	if !strings.Contains(buf.String(), "インメモリ") {
		t.Fatalf("フォールバックのログが無い: %q", buf.String())
	}
}

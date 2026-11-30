package redisx

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
	"time"
)

// 起動時に Redis が落ちている（接続拒否）場合、NewFromEnv は短時間で nil を返し（インメモリへ）、ログを残す。
// 起動時に nil になった後は再接続しない設計（Redis が後から起きても、タスク再起動までインメモリのまま）。
func TestNewFromEnv_ConnectionRefused_ReturnsNilFast(t *testing.T) {
	t.Setenv("REDIS_URL", "redis://127.0.0.1:1/0")
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	t0 := time.Now()
	c := NewFromEnv()
	if c != nil {
		t.Fatal("Redis 不通なのに nil でない")
	}
	if d := time.Since(t0); d > 2*time.Second {
		t.Fatalf("起動時の Redis 不通で %v ブロックした", d)
	}
	if !strings.Contains(buf.String(), "ping 失敗のためインメモリフォールバック") {
		t.Fatalf("フォールバックのログが無い: %q", buf.String())
	}
}

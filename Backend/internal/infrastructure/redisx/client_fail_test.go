package redisx

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
	"time"
)

// 接続失敗の各パターンで、NewFromEnv が止まらず nil（インメモリへ）を返し、原因が分かるログを出し、
// パスワードをログへ出さないこと。待ち受けは REDIS_INTEGRATION_AUTH_URL（requirepass=s3cret の redis, 平文）と
// REDIS_INTEGRATION_PLAIN_HOST（平文 redis の host:port）。未設定なら該当ケースは Skip。
func TestNewFromEnv_FailureModes(t *testing.T) {
	const pw = "s3cret"
	authAddr := os.Getenv("REDIS_INTEGRATION_AUTH_ADDR")   // 例 127.0.0.1:56391（requirepass=s3cret）
	plainAddr := os.Getenv("REDIS_INTEGRATION_PLAIN_ADDR") // 例 127.0.0.1:56390（認証なし・平文）
	tests := []struct {
		name    string
		url     string
		need    string
		wantLog string
	}{
		{"接続拒否", "rediss://:" + pw + "@127.0.0.1:1/0", "x", "ping 失敗"},
		{"URL不正（ポートが数字でない）", "rediss://:" + pw + "@127.0.0.1:abc/0", "x", "パースに失敗"},
		{"AUTH パスワード誤り", "redis://:wrong-pass@" + authAddr + "/0", authAddr, "ping 失敗"},
		{"AUTH 無しで認証必須サーバ", "redis://" + authAddr + "/0", authAddr, "ping 失敗"},
		{"平文サーバへ rediss（TLS 無し）", "rediss://:" + pw + "@" + plainAddr + "/0", plainAddr, "ping 失敗"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.need == "" {
				t.Skip("対応する環境変数が未設定")
			}
			t.Setenv("REDIS_URL", tt.url)
			var buf bytes.Buffer
			log.SetOutput(&buf)
			t.Cleanup(func() { log.SetOutput(os.Stderr) })

			t0 := time.Now()
			c := NewFromEnv()
			d := time.Since(t0)
			if c != nil {
				t.Fatal("失敗すべき接続なのに client が返った")
			}
			if d > 4*time.Second {
				t.Fatalf("起動が %v ブロックした", d)
			}
			out := buf.String()
			if !strings.Contains(out, tt.wantLog) || !strings.Contains(out, "インメモリフォールバック") {
				t.Fatalf("原因が分かるログが無い: %q", out)
			}
			if strings.Contains(out, pw) || strings.Contains(out, "wrong-pass") {
				t.Fatalf("ログにパスワードが出ている: %q", out)
			}
			t.Logf("%v: %s", d, strings.TrimSpace(out))
		})
	}
}

package redisx

import (
	"bytes"
	"context"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

// 接続失敗の各パターンで、NewFromEnv が止まらず、原因が分かるログを出し、パスワードをログへ出さないこと。
// URL 自体が不正なら nil（インメモリ固定）。URL が正しければ起動時に繋がらなくてもクライアントを返す
// （呼び出しごとにメモリへ落ち、復旧後は自動で Redis を使う）。待ち受けは REDIS_INTEGRATION_AUTH_URL（requirepass=s3cret の redis, 平文）と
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
		wantNil bool
	}{
		{"接続拒否", "rediss://:" + pw + "@127.0.0.1:1/0", "x", "起動時に Redis に繋がらない", false},
		{"URL不正（ポートが数字でない）", "rediss://:" + pw + "@127.0.0.1:abc/0", "x", "パースに失敗", true},
		{"AUTH パスワード誤り", "redis://:wrong-pass@" + authAddr + "/0", authAddr, "起動時に Redis に繋がらない", false},
		{"AUTH 無しで認証必須サーバ", "redis://" + authAddr + "/0", authAddr, "起動時に Redis に繋がらない", false},
		{"平文サーバへ rediss（TLS 無し）", "rediss://:" + pw + "@" + plainAddr + "/0", plainAddr, "起動時に Redis に繋がらない", false},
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
				t.Cleanup(func() { _ = c.Close() })
			}
			if tt.wantNil != (c == nil) {
				t.Fatalf("client nil=%v, want nil=%v", c == nil, tt.wantNil)
			}
			if d > 4*time.Second {
				t.Fatalf("起動が %v ブロックした", d)
			}
			out := buf.String()
			if !strings.Contains(out, tt.wantLog) || !strings.Contains(out, "インメモリ") {
				t.Fatalf("原因が分かるログが無い: %q", out)
			}
			if strings.Contains(out, pw) || strings.Contains(out, "wrong-pass") {
				t.Fatalf("ログにパスワードが出ている: %q", out)
			}
			t.Logf("%v: %s", d, strings.TrimSpace(out))
		})
	}
}

// 起動時に Redis が落ちていてもクライアントが返り、その後 Redis が起きたら同じクライアントで繋がること（再起動不要）。
// Redis 不要（miniredis を起動後に同じアドレスで立ち上げる）。
func TestNewFromEnv_RedisDownAtStartup_RecoversWithoutRestart(t *testing.T) {
	mr := miniredis.NewMiniRedis()
	if err := mr.StartAddr("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	addr := mr.Addr()
	mr.Close() // 起動時は不通にする

	t.Setenv("REDIS_URL", "redis://"+addr+"/0")
	log.SetOutput(&bytes.Buffer{})
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	c := NewFromEnv()
	if c == nil {
		t.Fatal("起動時に不通でも URL が正しければクライアントを返すべき")
	}
	t.Cleanup(func() { _ = c.Close() })
	if err := c.Ping(context.Background()).Err(); err == nil {
		t.Fatal("Redis 停止中なのに Ping が成功した")
	}

	mr2 := miniredis.NewMiniRedis()
	if err := mr2.StartAddr(addr); err != nil {
		t.Skipf("同じポートを再取得できない: %v", err)
	}
	t.Cleanup(mr2.Close)
	if err := c.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("Redis 復旧後に同じクライアントで繋がらない: %v", err)
	}
}

package queue_test

import (
	"context"
	"crypto/x509"
	"os"
	"testing"
	"time"

	"Backend/internal/infrastructure/redisx"
	"Backend/internal/queue"

	"github.com/redis/go-redis/v9"
)

// 実 Redis（AUTH + TLS = ElastiCache 相当）での接続確認（SOCAIAGENT-820）。
// 環境変数が無ければ Skip（CI は Redis なし）。
//
//	REDIS_INTEGRATION_TLS_URL=rediss://:<pass>@localhost:56380/0
//	REDIS_INTEGRATION_CA=<自己署名CAのPEMパス>
func integrationTLSClient(t *testing.T) (*redis.Client, string) {
	t.Helper()
	url := os.Getenv("REDIS_INTEGRATION_TLS_URL")
	caPath := os.Getenv("REDIS_INTEGRATION_CA")
	if url == "" || caPath == "" {
		t.Skip("REDIS_INTEGRATION_TLS_URL / REDIS_INTEGRATION_CA 未設定")
	}
	pem, err := os.ReadFile(caPath)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		t.Fatal("CA の読み込みに失敗")
	}
	opt, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	if opt.TLSConfig == nil {
		t.Fatal("rediss:// なのに TLSConfig が nil")
	}
	opt.TLSConfig.RootCAs = pool // テスト側だけで CA を信頼させる（本番コードは検証を省略しない）
	rdb := redis.NewClient(opt)
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb, url
}

func TestIntegration_TLSAuth_PingEnqueueDequeue(t *testing.T) {
	rdb, _ := integrationTLSClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatalf("go-redis PING: %v", err)
	}

	email := &stubEmail{}
	srv := queue.NewServer(rdb)
	srv.RegisterHandlers(email, &stubInterview{}, nil)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()

	c := queue.NewClient(rdb)
	defer c.Close()
	if err := c.EnqueueEmailVerification(queue.EmailVerificationPayload{UserID: 1, Email: "a@example.invalid", Token: "t"}); err != nil {
		t.Fatalf("asynq enqueue (TLS+AUTH): %v", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for email.verificationCalls.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("asynq ワーカーが TLS+AUTH でデキュー・実行できなかった")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// CA を信頼していない自己署名証明書は拒否される（本番コードが検証を省略していない確認）。
func TestIntegration_TLS_UntrustedCARejected(t *testing.T) {
	url := os.Getenv("REDIS_INTEGRATION_TLS_URL")
	if url == "" {
		t.Skip("REDIS_INTEGRATION_TLS_URL 未設定")
	}
	t.Setenv("REDIS_URL", url)
	// 起動時に繋がらなくてもクライアントは返る。ただし接続は検証失敗で通らない。
	rdb := redisx.NewFromEnv()
	if rdb == nil {
		t.Fatal("URL が正しいのでクライアントは返るはず")
	}
	defer rdb.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err == nil {
		t.Fatal("未信頼 CA なのに接続できた（証明書検証が効いていない）")
	}
}

func TestIntegration_Plain_NewFromEnvAndAsynq(t *testing.T) {
	url := os.Getenv("REDIS_INTEGRATION_URL")
	if url == "" {
		t.Skip("REDIS_INTEGRATION_URL 未設定")
	}
	t.Setenv("REDIS_URL", url)
	rdb := redisx.NewFromEnv()
	if rdb == nil {
		t.Fatal("NewFromEnv が nil")
	}
	defer rdb.Close()
	c := queue.NewClient(rdb)
	defer c.Close()
	if err := c.EnqueueEmailRegistration(queue.EmailRegistrationPayload{Email: "a@example.invalid", Token: "t"}); err != nil {
		t.Fatal(err)
	}
}

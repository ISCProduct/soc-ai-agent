package queue_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"Backend/internal/idempotency"
	"Backend/internal/queue"
)

// keyRecorder は、各メールの配送に届いた ctx の冪等キーを種別ごとに記録する。
type keyRecorder struct {
	mu   sync.Mutex
	keys map[string][]string
}

func (r *keyRecorder) add(kind string, ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.keys == nil {
		r.keys = map[string][]string{}
	}
	r.keys[kind] = append(r.keys[kind], idempotency.Key(ctx))
	return nil
}

func (r *keyRecorder) snapshot() map[string][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string][]string{}
	for k, v := range r.keys {
		out[k] = append([]string(nil), v...)
	}
	return out
}

func (r *keyRecorder) DeliverVerificationEmail(ctx context.Context, _ uint, _ string) error {
	return r.add(queue.TaskEmailVerification, ctx)
}
func (r *keyRecorder) DeliverReVerificationEmail(ctx context.Context, _ uint, _ string) error {
	return r.add(queue.TaskEmailReVerification, ctx)
}
func (r *keyRecorder) DeliverPasswordResetEmail(ctx context.Context, _ uint, _ string) error {
	return r.add(queue.TaskEmailPasswordReset, ctx)
}
func (r *keyRecorder) DeliverRegistrationEmail(ctx context.Context, _ string) error {
	return r.add(queue.TaskEmailRegistration, ctx)
}
func (r *keyRecorder) DeliverCompanyInvite(ctx context.Context, _ uint, _ string) error {
	return r.add(queue.TaskEmailCompanyInvite, ctx)
}
func (r *keyRecorder) DeliverCompanyPasswordReset(ctx context.Context, _ uint, _ string) error {
	return r.add(queue.TaskEmailCompanyPasswordReset, ctx)
}
func (r *keyRecorder) DeliverScoutOffer(ctx context.Context, _, _ uint, _ string) error {
	return r.add(queue.TaskEmailScoutOffer, ctx)
}

// SOCAIAGENT-975: メールのジョブはどれも、「ジョブの種別/ジョブ ID」の冪等キーを ctx に載せて配送へ渡す。
// キーにはメールアドレス・トークン・本文を入れず、ジョブごとに違う。
func TestEmailJobs_冪等キーをジョブの種別とIDで渡す(t *testing.T) {
	t.Setenv("TOKEN_ENCRYPTION_KEY", "test-sealing-key")
	rdb := newMiniRedis(t)
	client := queue.NewClient(rdb)
	defer client.Close()
	rec := &keyRecorder{}
	srv := queue.NewServer(rdb)
	srv.RegisterHandlers(rec, nil, nil)
	srv.RegisterCompanyEmailHandlers(rec, rec)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()

	const secret = "secret-token-975"
	enqueue := []func() error{
		func() error { return client.EnqueueEmailVerification(1, secret) },
		func() error { return client.EnqueueEmailVerification(2, secret) }, // 同じ種別の別ジョブ
		func() error { return client.EnqueueEmailReVerification(1, secret) },
		func() error { return client.EnqueueEmailPasswordReset(1, secret) },
		func() error { return client.EnqueueEmailRegistration(secret) },
		func() error { return client.EnqueueCompanyInvite(1, secret) },
		func() error { return client.EnqueueCompanyPasswordReset(1, secret) },
		func() error { return client.EnqueueScoutOffer(1, 2, secret) },
	}
	for _, f := range enqueue {
		if err := f(); err != nil {
			t.Fatal(err)
		}
	}
	kinds := []string{queue.TaskEmailVerification, queue.TaskEmailReVerification, queue.TaskEmailPasswordReset,
		queue.TaskEmailRegistration, queue.TaskEmailCompanyInvite, queue.TaskEmailCompanyPasswordReset, queue.TaskEmailScoutOffer}
	deadline := time.Now().Add(10 * time.Second)
	var got map[string][]string
	for {
		got = rec.snapshot()
		n := 0
		for _, v := range got {
			n += len(v)
		}
		if n == len(enqueue) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("配送されない: %v", got)
		}
		time.Sleep(50 * time.Millisecond)
	}
	seen := map[string]bool{}
	for _, kind := range kinds {
		for _, key := range got[kind] {
			id, ok := strings.CutPrefix(key, kind+"/")
			if !ok || id == "" {
				t.Errorf("%s の冪等キー = %q, want %q + ジョブ ID", kind, key, kind+"/")
			}
			if strings.Contains(key, secret) || strings.Contains(key, "@") {
				t.Errorf("%s の冪等キーにトークン・メールアドレスが入っている: %q", kind, key)
			}
			if seen[key] {
				t.Errorf("別のジョブで同じ冪等キー: %q", key)
			}
			seen[key] = true
		}
	}
	if len(got[queue.TaskEmailVerification]) != 2 {
		t.Fatalf("確認メールの配送 = %v, want 2 件", got[queue.TaskEmailVerification])
	}
}

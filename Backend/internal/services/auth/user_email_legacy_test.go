package auth

import (
	"testing"
	"time"

	"Backend/internal/models"
	"Backend/internal/queue"

	"github.com/alicebob/miniredis/v2"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

// SOCAIAGENT-969: ローリングデプロイ中に旧タスクの API が積んだ旧形式のジョブ（宛先・トークンが平文）を、
// 新タスクのワーカーが取り出しても届く。旧ペイロードの宛先は使わず、トークンを照合してから DB の宛先へ送る。
// 旧 API と同じ形のジョブを asynq に直接積み、本物のワーカーと配送を通す。
func TestUserEmailJobs_デプロイ中に積まれた旧形式のジョブも届く(t *testing.T) {
	t.Setenv("TOKEN_ENCRYPTION_KEY", "test-sealing-key")
	t.Setenv("APP_URL", "https://app.example.test")
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	raw := asynq.NewClient(queue.RedisOptFromClient(rdb))
	t.Cleanup(func() { _ = raw.Close() })

	future := time.Now().Add(time.Hour)
	hash := hashPasswordResetToken("reset-token")
	repo := &userRepoAuthStub{user: &models.User{ID: 3, Email: "student@example.com", Name: "学生",
		EmailVerificationToken: "verify-token", EmailVerificationExpires: &future,
		PasswordResetTokenHash: &hash, PasswordResetExpiresAt: &future}}
	pending := &memPendingRepo{}
	if err := pending.Create(&models.PendingRegistration{Email: "new@example.com", Token: "reg-token", ExpiresAt: future}); err != nil {
		t.Fatal(err)
	}
	mail := &recordingMail{}
	d := NewUserEmailDelivery(repo, pending, nil)
	d.mail = mail
	srv := queue.NewServer(rdb)
	srv.RegisterHandlers(d, nil, nil)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Shutdown)

	// 旧 API が積んでいた形（client.go の旧 EmailVerificationPayload など）。宛先は古い・誤った値でも DB の宛先へ送る
	legacy := map[string]string{
		queue.TaskEmailVerification:  `{"user_id":3,"email":"old@example.com","name":"学生","token":"verify-token","app_url":"http://old"}`,
		queue.TaskEmailPasswordReset: `{"email":"student@example.com","token":"reset-token","app_url":"http://old"}`,
		queue.TaskEmailRegistration:  `{"email":"old@example.com","token":"reg-token"}`,
	}
	for typ, payload := range legacy {
		if _, err := raw.Enqueue(asynq.NewTask(typ, []byte(payload)), asynq.Queue(queue.QueueCritical)); err != nil {
			t.Fatal(err)
		}
	}
	// 再発行で古くなったトークンの旧形式は送らない
	if _, err := raw.Enqueue(asynq.NewTask(queue.TaskEmailReVerification,
		[]byte(`{"user_id":3,"email":"student@example.com","token":"stale-token"}`)), asynq.Queue(queue.QueueCritical)); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(10 * time.Second)
	for len(mail.all()) < 3 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(500 * time.Millisecond) // 古いトークンのジョブも処理されるのを待つ
	got := map[string]sentMail{}
	for _, m := range mail.all() {
		got[m.kind] = m
	}
	if len(mail.all()) != 3 {
		t.Fatalf("送信 = %+v, want 3 通（古いトークンの再認証は送らない）", mail.all())
	}
	if v := got["verification"]; v.to != "student@example.com" || v.token != "verify-token" || v.appURL != "https://app.example.test" {
		t.Fatalf("認証メール = %+v, want DB の宛先・設定のリンク先", v)
	}
	if r := got["reset"]; r.to != "student@example.com" || r.token != "reset-token" {
		t.Fatalf("再設定メール = %+v", r)
	}
	if r := got["registration"]; r.to != "new@example.com" || r.token != "reg-token" {
		t.Fatalf("仮登録メール = %+v, want 仮登録の宛先", r)
	}
}

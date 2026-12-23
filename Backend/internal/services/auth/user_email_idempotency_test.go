package auth

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"Backend/internal/models"
	"Backend/internal/queue"
	"Backend/internal/services/email"

	"github.com/alicebob/miniredis/v2"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
	"github.com/resend/resend-go/v3"
)

// fakeResendAPI は Resend の API の代わり。届いたリクエストの冪等キーと本文を記録し、最初の 1 回だけ 500 を返す
// （Resend 側で送れたのに、応答を受け取れず失敗扱いになった試行を真似る）。
type fakeResendAPI struct {
	mu     sync.Mutex
	keys   []string
	bodies []string
}

func (f *fakeResendAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.keys = append(f.keys, r.Header.Get("Idempotency-Key"))
	f.bodies = append(f.bodies, string(body))
	n := len(f.keys)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost || r.URL.Path != "/emails" {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"not found"}`))
		return
	}
	if n == 1 {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"temporary failure"}`))
		return
	}
	_, _ = w.Write([]byte(`{"id":"email-1"}`))
}

func (f *fakeResendAPI) requests() ([]string, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.keys...), append([]string(nil), f.bodies...)
}

// SOCAIAGENT-975: キューのジョブから送るメールには、ジョブ ID 由来の冪等キーを付けて Resend へ送る。
// 再試行でも同じキーになるので、前の試行で送れていたメールを Resend はもう一度送らない。
// 本番と同じ経路（asynq のワーカー → 配送 → メールサービス → 本物の resend-go クライアント）を通し、
// Resend の API だけを httptest に置き換える。
func TestUserEmailJobs_再試行でも同じ冪等キーで送る(t *testing.T) {
	t.Setenv("TOKEN_ENCRYPTION_KEY", "test-sealing-key")
	t.Setenv("APP_URL", "https://app.example.test")
	api := &fakeResendAPI{}
	apiSrv := httptest.NewServer(api)
	t.Cleanup(apiSrv.Close)
	rc := resend.NewClient("re_test_key")
	base, err := url.Parse(apiSrv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	rc.BaseURL = base
	mail := email.NewEmailServiceWithResendClient(rc, "noreply@example.com")

	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	qc := queue.NewClient(rdb)
	t.Cleanup(func() { _ = qc.Close() })
	insp := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	t.Cleanup(func() { _ = insp.Close() })

	repo := &resetRepoStub{userRepoAuthStub: userRepoAuthStub{user: &models.User{ID: 3, Email: "student@example.com"}}}
	pending := &memPendingRepo{}
	svc := NewAuthService(repo, pending, nil)
	svc.SetJobEnqueuer(&queue.EnqueuerAdapter{Client: qc})
	srv := queue.NewServer(rdb)
	srv.RegisterHandlers(NewUserEmailDelivery(repo, pending, mail), nil, nil)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Shutdown)

	if err := svc.RequestPasswordReset("student@example.com"); err != nil {
		t.Fatalf("RequestPasswordReset: %v", err)
	}
	// 1 回目の試行は 500 で失敗し、ジョブは再試行待ちになる。待たずにすぐ再試行させる。
	var retryID string
	deadline := time.Now().Add(10 * time.Second)
	for retryID == "" {
		if time.Now().After(deadline) {
			keys, _ := api.requests()
			t.Fatalf("再試行待ちのジョブにならない: requests=%d", len(keys))
		}
		tasks, err := insp.ListRetryTasks(queue.QueueCritical)
		if err == nil && len(tasks) == 1 {
			retryID = tasks[0].ID
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := insp.RunTask(queue.QueueCritical, retryID); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(10 * time.Second)
	for {
		keys, _ := api.requests()
		if len(keys) >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("再試行で送信されない: requests=%d", len(keys))
		}
		time.Sleep(50 * time.Millisecond)
	}

	keys, bodies := api.requests()
	if len(keys) != 2 {
		t.Fatalf("Resend へのリクエスト = %d 回, want 2（1 回目の失敗と再試行）", len(keys))
	}
	want := queue.TaskEmailPasswordReset + "/" + retryID
	if keys[0] != want || keys[1] != want {
		t.Fatalf("冪等キー = %q / %q, want 両方 %q（ジョブの種別/ジョブ ID）", keys[0], keys[1], want)
	}
	if bodies[0] != bodies[1] {
		t.Fatalf("再試行で本文が変わった（同じキーで本文が違うと Resend は 409 を返す）:\n%s\n%s", bodies[0], bodies[1])
	}
	if strings.Contains(keys[0], "student@example.com") || strings.Contains(keys[0], "@") {
		t.Fatalf("冪等キーにメールアドレスが入っている: %q", keys[0])
	}
	if !strings.Contains(bodies[0], "student@example.com") {
		t.Fatalf("DB の宛先へ送っていない: %s", bodies[0])
	}
}

// キューの外から直接送るとき（Redis が無い・投入に失敗した）は、元になるジョブ ID が無いので冪等キーを付けない。
func TestEmailService_ジョブ以外からの送信は冪等キーを付けない(t *testing.T) {
	api := &fakeResendAPI{}
	apiSrv := httptest.NewServer(api)
	t.Cleanup(apiSrv.Close)
	rc := resend.NewClient("re_test_key")
	base, err := url.Parse(apiSrv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	rc.BaseURL = base
	mail := email.NewEmailServiceWithResendClient(rc, "noreply@example.com")

	_ = mail.SendPasswordResetEmail("student@example.com", "tok", "https://app.example.test") // 1 回目は 500
	if err := mail.SendPasswordResetEmail("student@example.com", "tok", "https://app.example.test"); err != nil {
		t.Fatalf("送信に失敗: %v", err)
	}
	keys, _ := api.requests()
	if len(keys) != 2 || keys[0] != "" || keys[1] != "" {
		t.Fatalf("冪等キー = %q, want 付けない", keys)
	}
}

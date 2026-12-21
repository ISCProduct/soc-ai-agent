package queue_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"Backend/internal/queue"

	"github.com/hibiken/asynq"
)

// 学生向けメールのジョブ（SOCAIAGENT-969）。企業向けメール（SOCAIAGENT-953）と同じ作りにした。
// companyEmailRedis と同じく、REDIS_INTEGRATION_URL があれば実 Redis、無ければ miniredis で同じ経路を通す。

type userEmailCall struct {
	kind   string
	userID uint
	token  string
}

// stubUserEmail は送信の代わりに呼び出しを記録する。fail が非 nil ならそのエラーを返す。
type stubUserEmail struct {
	mu    sync.Mutex
	calls []userEmailCall
	fail  error
}

func (s *stubUserEmail) record(c userEmailCall) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, c)
	return s.fail
}

func (s *stubUserEmail) DeliverVerificationEmail(_ context.Context, userID uint, token string) error {
	return s.record(userEmailCall{"verification", userID, token})
}

func (s *stubUserEmail) DeliverReVerificationEmail(_ context.Context, userID uint, token string) error {
	return s.record(userEmailCall{"reverification", userID, token})
}

func (s *stubUserEmail) DeliverPasswordResetEmail(_ context.Context, userID uint, token string) error {
	return s.record(userEmailCall{"reset", userID, token})
}

func (s *stubUserEmail) DeliverRegistrationEmail(_ context.Context, token string) error {
	return s.record(userEmailCall{"registration", 0, token})
}

// DeliverLegacyPasswordResetEmail は旧形式の再設定。種別にメールアドレスを付けて記録する。
func (s *stubUserEmail) DeliverLegacyPasswordResetEmail(_ context.Context, email, token string) error {
	return s.record(userEmailCall{"legacy-reset:" + email, 0, token})
}

func (s *stubUserEmail) snapshot() []userEmailCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]userEmailCall(nil), s.calls...)
}

func enqueueAllUserEmails(t *testing.T, c *queue.Client) {
	t.Helper()
	if err := c.EnqueueEmailVerification(21, "verify-secret-token"); err != nil {
		t.Fatalf("verification: %v", err)
	}
	if err := c.EnqueueEmailReVerification(22, "reverify-secret-token"); err != nil {
		t.Fatalf("reverification: %v", err)
	}
	if err := c.EnqueueEmailPasswordReset(23, "reset-secret-token"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if err := c.EnqueueEmailRegistration("register-secret-token"); err != nil {
		t.Fatalf("registration: %v", err)
	}
}

func TestUserEmailJobs_投入からワーカーの送信まで届き完了後に残さない(t *testing.T) {
	rdb := companyEmailRedis(t)
	c := queue.NewClient(rdb)
	t.Cleanup(func() { _ = c.Close() })

	stub := &stubUserEmail{}
	srv := queue.NewServer(rdb)
	srv.RegisterHandlers(stub, &stubInterview{}, nil)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Shutdown)

	enqueueAllUserEmails(t, c)

	deadline := time.Now().Add(10 * time.Second)
	for len(stub.snapshot()) < 4 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	got := map[string]userEmailCall{}
	for _, call := range stub.snapshot() {
		got[call.kind] = call
	}
	want := map[string]userEmailCall{
		"verification":   {"verification", 21, "verify-secret-token"},
		"reverification": {"reverification", 22, "reverify-secret-token"},
		"reset":          {"reset", 23, "reset-secret-token"},
		"registration":   {"registration", 0, "register-secret-token"},
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: got %+v want %+v", k, got[k], w)
		}
	}

	// 送信が済んだジョブは completed にも残らない。
	inspector := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	t.Cleanup(func() { _ = inspector.Close() })
	deadline = time.Now().Add(5 * time.Second)
	for {
		info, err := inspector.GetQueueInfo(queue.QueueCritical)
		if err != nil {
			t.Fatal(err)
		}
		if info.Pending == 0 && info.Active == 0 {
			if info.Completed != 0 {
				t.Fatalf("完了したジョブが %d 件残っている", info.Completed)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("ジョブが終わらない: %+v", info)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestUserEmailJobs_中身はIDと暗号文だけで完了後に残さない設定(t *testing.T) {
	rdb := companyEmailRedis(t)
	c := queue.NewClient(rdb)
	t.Cleanup(func() { _ = c.Close() })
	inspector := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	t.Cleanup(func() { _ = inspector.Close() })

	enqueueAllUserEmails(t, c)

	tasks, err := inspector.ListPendingTasks(queue.QueueCritical)
	if err != nil {
		t.Fatal(err)
	}
	wantKeys := map[string][]string{
		queue.TaskEmailVerification:   {"sealed", "user_id"},
		queue.TaskEmailReVerification: {"sealed", "user_id"},
		queue.TaskEmailPasswordReset:  {"sealed", "user_id"},
		queue.TaskEmailRegistration:   {"sealed"},
	}
	seen := map[string]bool{}
	for _, tk := range tasks {
		keys, ok := wantKeys[tk.Type]
		if !ok {
			continue
		}
		seen[tk.Type] = true
		if tk.MaxRetry != 5 || tk.Timeout != 2*time.Minute {
			t.Errorf("%s MaxRetry=%d Timeout=%v, want 5 / 2m（これまでと同じ）", tk.Type, tk.MaxRetry, tk.Timeout)
		}
		if tk.Retention != 0 {
			t.Errorf("%s Retention=%v, want 0（完了後に残さない）", tk.Type, tk.Retention)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(tk.Payload, &fields); err != nil {
			t.Fatal(err)
		}
		if len(fields) != len(keys) {
			t.Errorf("%s のペイロードの項目 = %s, want %v だけ", tk.Type, tk.Payload, keys)
		}
		for _, k := range keys {
			if _, ok := fields[k]; !ok {
				t.Errorf("%s のペイロードに %q が無い: %s", tk.Type, k, tk.Payload)
			}
		}
		body := string(tk.Payload)
		for _, secret := range []string{"verify-secret-token", "reverify-secret-token", "reset-secret-token", "register-secret-token", "@"} {
			if strings.Contains(body, secret) {
				t.Errorf("%s のペイロードに平文 %q が含まれる: %s", tk.Type, secret, body)
			}
		}
	}
	for typ := range wantKeys {
		if !seen[typ] {
			t.Errorf("%s が critical キューに無い", typ)
		}
	}
}

func TestUserEmailJobs_暗号鍵が無ければ投入しない(t *testing.T) {
	rdb := companyEmailRedis(t)
	t.Setenv("TOKEN_ENCRYPTION_KEY", "")
	c := queue.NewClient(rdb)
	t.Cleanup(func() { _ = c.Close() })

	// 鍵無しで暗号化すると誰でも復号できるので、投入せずエラーを返して呼び出し側の直接送信に任せる。
	for name, enqueue := range map[string]func() error{
		"verification":   func() error { return c.EnqueueEmailVerification(21, "t") },
		"reverification": func() error { return c.EnqueueEmailReVerification(22, "t") },
		"reset":          func() error { return c.EnqueueEmailPasswordReset(23, "t") },
		"registration":   func() error { return c.EnqueueEmailRegistration("t") },
	} {
		if err := enqueue(); err == nil {
			t.Errorf("%s: 鍵が無いのに投入できた", name)
		}
	}
}

// ローリングデプロイ中に旧タスクの API が積んだ旧形式のジョブ（宛先・トークンが平文）も、捨てずに配送へ渡す。
// 配送はユーザー ID（再設定はメールアドレス）とトークンで、新形式と同じく DB の照合を通してから DB の宛先へ送る。
func TestUserEmailHandlers_旧形式のジョブも配送の照合へ渡す(t *testing.T) {
	t.Setenv("TOKEN_ENCRYPTION_KEY", "test-sealing-key")
	tests := []struct {
		typ, payload string
		want         []userEmailCall
	}{
		{queue.TaskEmailVerification, `{"user_id":1,"email":"a@example.com","name":"A","token":"t1","app_url":"http://x"}`,
			[]userEmailCall{{"verification", 1, "t1"}}},
		{queue.TaskEmailReVerification, `{"user_id":2,"email":"a@example.com","name":"A","token":"t2","app_url":"http://x"}`,
			[]userEmailCall{{"reverification", 2, "t2"}}},
		{queue.TaskEmailPasswordReset, `{"email":"a@example.com","token":"t3","app_url":"http://x"}`,
			[]userEmailCall{{"legacy-reset:a@example.com", 0, "t3"}}},
		{queue.TaskEmailRegistration, `{"email":"a@example.com","token":"t4"}`,
			[]userEmailCall{{"registration", 0, "t4"}}},
		// トークンの無い旧形式は、照合できないので送らずに完了する
		{queue.TaskEmailVerification, `{"user_id":1,"email":"a@example.com"}`, nil},
		{queue.TaskEmailPasswordReset, `{"email":"a@example.com"}`, nil},
		{queue.TaskEmailRegistration, `{"email":"a@example.com"}`, nil},
		// 宛先の手がかりが無い再設定（ユーザー ID もメールアドレスも無い）も送らない
		{queue.TaskEmailPasswordReset, `{"token":"t5"}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.typ+" "+tt.payload, func(t *testing.T) {
			stub := &stubUserEmail{}
			err := queue.UserEmailHandlerForTest(tt.typ, stub).ProcessTask(context.Background(), asynq.NewTask(tt.typ, []byte(tt.payload)))
			if err != nil {
				t.Fatalf("err=%v, want nil", err)
			}
			if got := stub.snapshot(); !slices.Equal(got, tt.want) {
				t.Fatalf("配送 = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// 旧形式でも、送信エラーは再試行させ、エラー文にメールアドレスを残さない。
func TestUserEmailHandlers_旧形式の送信エラーは再試行させ宛先を残さない(t *testing.T) {
	t.Setenv("TOKEN_ENCRYPTION_KEY", "test-sealing-key")
	stub := &stubUserEmail{fail: errors.New("smtp rcpt failed: a@example.com")}
	for typ, payload := range map[string]string{
		queue.TaskEmailVerification:  `{"user_id":1,"email":"a@example.com","token":"t"}`,
		queue.TaskEmailPasswordReset: `{"email":"a@example.com","token":"t"}`,
		queue.TaskEmailRegistration:  `{"email":"a@example.com","token":"t"}`,
	} {
		err := queue.UserEmailHandlerForTest(typ, stub).ProcessTask(context.Background(), asynq.NewTask(typ, []byte(payload)))
		if err == nil || errors.Is(err, asynq.SkipRetry) {
			t.Fatalf("%s: err=%v, want 再試行させるエラー", typ, err)
		}
		if strings.Contains(err.Error(), "a@example.com") {
			t.Fatalf("%s: エラー文にメールアドレスが残った: %v", typ, err)
		}
	}
}

func TestUserEmailHandlers_壊れたペイロードと付け替えは再試行しない(t *testing.T) {
	rdb := companyEmailRedis(t)
	c := queue.NewClient(rdb)
	t.Cleanup(func() { _ = c.Close() })
	enqueueAllUserEmails(t, c)

	var verify queue.UserEmailPayload
	if err := json.Unmarshal(pendingPayload(t, rdb, queue.TaskEmailVerification), &verify); err != nil {
		t.Fatal(err)
	}
	var registration queue.RegistrationEmailPayload
	if err := json.Unmarshal(pendingPayload(t, rdb, queue.TaskEmailRegistration), &registration); err != nil {
		t.Fatal(err)
	}
	mustJSON := func(v any) []byte {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	stub := &stubUserEmail{}
	cases := []struct {
		name    string
		typ     string
		payload []byte
	}{
		{"JSONでない", queue.TaskEmailVerification, []byte("{")},
		{"復号できない", queue.TaskEmailPasswordReset, []byte(`{"user_id":1,"sealed":"bm90LXNlYWxlZA=="}`)},
		{"認証を別のユーザーIDへ", queue.TaskEmailVerification, mustJSON(queue.UserEmailPayload{UserID: 99, Sealed: verify.Sealed})},
		{"認証を再設定の種別へ", queue.TaskEmailPasswordReset, mustJSON(verify)},
		{"仮登録の暗号文を認証の種別へ", queue.TaskEmailVerification, mustJSON(queue.UserEmailPayload{UserID: 21, Sealed: registration.Sealed})},
		{"認証の暗号文を仮登録の種別へ", queue.TaskEmailRegistration, mustJSON(queue.RegistrationEmailPayload{Sealed: verify.Sealed})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := queue.UserEmailHandlerForTest(tc.typ, stub).ProcessTask(context.Background(), asynq.NewTask(tc.typ, tc.payload))
			if !errors.Is(err, asynq.SkipRetry) {
				t.Fatalf("err=%v, want SkipRetry", err)
			}
		})
	}
	if calls := stub.snapshot(); len(calls) != 0 {
		t.Fatalf("壊れた・付け替えたペイロードで送信が呼ばれた: %+v", calls)
	}

	// 元のペイロードはそのまま送れる（付け替えだけが弾かれる）。
	h := queue.UserEmailHandlerForTest(queue.TaskEmailVerification, stub)
	if err := h.ProcessTask(context.Background(), asynq.NewTask(queue.TaskEmailVerification, mustJSON(verify))); err != nil {
		t.Fatalf("元のペイロード: %v", err)
	}
	if calls := stub.snapshot(); len(calls) != 1 || calls[0] != (userEmailCall{"verification", 21, "verify-secret-token"}) {
		t.Fatalf("元のペイロードの送信 = %+v", calls)
	}
}

func TestUserEmailHandlers_送信エラーは再試行させ宛先を残さない(t *testing.T) {
	rdb := companyEmailRedis(t)
	c := queue.NewClient(rdb)
	t.Cleanup(func() { _ = c.Close() })
	enqueueAllUserEmails(t, c)

	stub := &stubUserEmail{fail: errors.New("550 mailbox unavailable: taro.yamada@example.com")}
	for _, typ := range []string{queue.TaskEmailVerification, queue.TaskEmailReVerification, queue.TaskEmailPasswordReset, queue.TaskEmailRegistration} {
		t.Run(typ, func(t *testing.T) {
			err := queue.UserEmailHandlerForTest(typ, stub).ProcessTask(context.Background(), asynq.NewTask(typ, pendingPayload(t, rdb, typ)))
			if err == nil || errors.Is(err, asynq.SkipRetry) {
				t.Fatalf("err=%v, want 再試行するエラー", err)
			}
			if strings.Contains(err.Error(), "taro.yamada@example.com") {
				t.Fatalf("エラーに宛先が残る: %v", err)
			}
		})
	}
}

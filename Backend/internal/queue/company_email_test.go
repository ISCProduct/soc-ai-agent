package queue_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"Backend/internal/infrastructure/redisx"
	"Backend/internal/queue"

	"github.com/alicebob/miniredis/v2"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

// 企業向けメールのジョブ（SOCAIAGENT-953）。
// REDIS_INTEGRATION_URL があれば実 Redis、無ければ miniredis で同じ経路（投入→asynq ワーカー→送信）を通す。
func companyEmailRedis(t *testing.T) *redis.Client {
	t.Helper()
	t.Setenv("TOKEN_ENCRYPTION_KEY", "test-sealing-key")
	if url := os.Getenv("REDIS_INTEGRATION_URL"); url != "" {
		opt, err := redisx.ParseOptions(url)
		if err != nil {
			t.Fatal(err)
		}
		rdb := redis.NewClient(opt)
		t.Cleanup(func() { _ = rdb.Close() })
		if err := rdb.FlushDB(context.Background()).Err(); err != nil {
			t.Fatal(err)
		}
		return rdb
	}
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

type deliveryCall struct {
	kind   string
	id     uint
	userID uint
	secret string
}

// stubCompanyEmail は送信の代わりに呼び出しを記録する。failFirst なら各種別の1回目だけ失敗する。
type stubCompanyEmail struct {
	mu        sync.Mutex
	calls     []deliveryCall
	failFirst bool
	failed    map[string]bool
}

func (s *stubCompanyEmail) record(c deliveryCall) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, c)
	if s.failFirst && !s.failed[c.kind] {
		if s.failed == nil {
			s.failed = map[string]bool{}
		}
		s.failed[c.kind] = true
		return errors.New("mail provider unavailable")
	}
	return nil
}

func (s *stubCompanyEmail) DeliverCompanyInvite(_ context.Context, id uint, token string) error {
	return s.record(deliveryCall{kind: "invite", id: id, secret: token})
}

func (s *stubCompanyEmail) DeliverCompanyPasswordReset(_ context.Context, id uint, token string) error {
	return s.record(deliveryCall{kind: "reset", id: id, secret: token})
}

func (s *stubCompanyEmail) DeliverScoutOffer(_ context.Context, scoutID, userID uint, message string) error {
	return s.record(deliveryCall{kind: "scout", id: scoutID, userID: userID, secret: message})
}

func (s *stubCompanyEmail) snapshot() []deliveryCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]deliveryCall(nil), s.calls...)
}

func enqueueAllCompanyEmails(t *testing.T, c *queue.Client) {
	t.Helper()
	if err := c.EnqueueCompanyInvite(11, "invite-secret-token"); err != nil {
		t.Fatalf("invite: %v", err)
	}
	if err := c.EnqueueCompanyPasswordReset(12, "reset-secret-token"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if err := c.EnqueueScoutOffer(13, 101, "山田さん、デモ株式会社です"); err != nil {
		t.Fatalf("scout: %v", err)
	}
}

func waitCalls(t *testing.T, s *stubCompanyEmail, n int) []deliveryCall {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if calls := s.snapshot(); len(calls) >= n {
			return calls
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("ワーカーの送信呼び出しが %d 回に届かない: %+v", n, s.snapshot())
	return nil
}

func TestCompanyEmailJobs_投入からワーカーの送信まで届く(t *testing.T) {
	rdb := companyEmailRedis(t)
	c := queue.NewClient(rdb)
	t.Cleanup(func() { _ = c.Close() })

	stub := &stubCompanyEmail{}
	srv := queue.NewServer(rdb)
	srv.RegisterCompanyEmailHandlers(stub, stub)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Shutdown)

	enqueueAllCompanyEmails(t, c)

	got := map[string]deliveryCall{}
	for _, call := range waitCalls(t, stub, 3) {
		got[call.kind] = call
	}
	want := map[string]deliveryCall{
		"invite": {kind: "invite", id: 11, secret: "invite-secret-token"},
		"reset":  {kind: "reset", id: 12, secret: "reset-secret-token"},
		"scout":  {kind: "scout", id: 13, userID: 101, secret: "山田さん、デモ株式会社です"},
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: got %+v want %+v", k, got[k], w)
		}
	}

	// 送信が済んだジョブは completed にも残らない。
	inspector := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	t.Cleanup(func() { _ = inspector.Close() })
	deadline := time.Now().Add(5 * time.Second)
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

func TestCompanyEmailJobs_1回目に失敗しても再試行で送られる(t *testing.T) {
	rdb := companyEmailRedis(t)
	c := queue.NewClient(rdb)
	t.Cleanup(func() { _ = c.Close() })
	inspector := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	t.Cleanup(func() { _ = inspector.Close() })

	stub := &stubCompanyEmail{failFirst: true}
	srv := queue.NewServer(rdb)
	srv.RegisterCompanyEmailHandlers(stub, stub)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Shutdown)

	enqueueAllCompanyEmails(t, c)
	waitCalls(t, stub, 3)

	// 1回目の失敗で retry に移る。既定の待ち（十数秒〜）を待たず、すぐ再実行させる。
	deadline := time.Now().Add(10 * time.Second)
	moved := 0
	for moved < 3 && time.Now().Before(deadline) {
		n, err := inspector.RunAllRetryTasks(queue.QueueCritical)
		if err != nil {
			t.Fatal(err)
		}
		moved += n
		time.Sleep(50 * time.Millisecond)
	}
	if moved != 3 {
		t.Fatalf("retry に移ったジョブ=%d, want 3（失敗が再試行に回っていない）", moved)
	}
	calls := waitCalls(t, stub, 6)
	perKind := map[string]int{}
	for _, call := range calls {
		perKind[call.kind]++
	}
	for _, k := range []string{"invite", "reset", "scout"} {
		if perKind[k] != 2 {
			t.Errorf("%s の送信回数=%d, want 2（1回目失敗→再試行で成功）", k, perKind[k])
		}
	}
}

func TestCompanyEmailJobs_最大5回再試行し平文を持たず完了後に残さない(t *testing.T) {
	rdb := companyEmailRedis(t)
	c := queue.NewClient(rdb)
	t.Cleanup(func() { _ = c.Close() })
	inspector := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	t.Cleanup(func() { _ = inspector.Close() })

	enqueueAllCompanyEmails(t, c)

	tasks, err := inspector.ListPendingTasks(queue.QueueCritical)
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]bool{}
	for _, tk := range tasks {
		types[tk.Type] = true
		if tk.MaxRetry != 5 {
			t.Errorf("%s MaxRetry=%d, want 5", tk.Type, tk.MaxRetry)
		}
		if tk.Timeout != 2*time.Minute {
			t.Errorf("%s Timeout=%v, want 2m", tk.Type, tk.Timeout)
		}
		if tk.Retention != 0 {
			t.Errorf("%s Retention=%v, want 0（完了後に残さない）", tk.Type, tk.Retention)
		}
		body := string(tk.Payload)
		for _, secret := range []string{"invite-secret-token", "reset-secret-token", "山田", "デモ株式会社", "@"} {
			if strings.Contains(body, secret) {
				t.Errorf("%s のペイロードに平文 %q が含まれる: %s", tk.Type, secret, body)
			}
		}
	}
	for _, typ := range []string{queue.TaskEmailCompanyInvite, queue.TaskEmailCompanyPasswordReset, queue.TaskEmailScoutOffer} {
		if !types[typ] {
			t.Errorf("%s が critical キューに無い: %v", typ, types)
		}
	}
}

func TestCompanyEmailJobs_暗号鍵が無ければ投入しない(t *testing.T) {
	rdb := companyEmailRedis(t)
	t.Setenv("TOKEN_ENCRYPTION_KEY", "")
	c := queue.NewClient(rdb)
	t.Cleanup(func() { _ = c.Close() })

	// 鍵無しで暗号化すると誰でも復号できるので、投入せずエラーを返して呼び出し側の直接送信に任せる。
	if err := c.EnqueueCompanyInvite(11, "invite-secret-token"); err == nil {
		t.Fatal("鍵が無いのに投入できた")
	}
	if err := c.EnqueueCompanyPasswordReset(12, "reset-secret-token"); err == nil {
		t.Fatal("鍵が無いのに投入できた")
	}
	if err := c.EnqueueScoutOffer(13, 101, "本文"); err == nil {
		t.Fatal("鍵が無いのに投入できた")
	}
}

func TestCompanyEmailHandlers_壊れたペイロードは再試行しない(t *testing.T) {
	t.Setenv("TOKEN_ENCRYPTION_KEY", "test-sealing-key")
	stub := &stubCompanyEmail{}
	cases := []struct {
		name    string
		typ     string
		payload string
	}{
		{"招待_JSONでない", queue.TaskEmailCompanyInvite, "{"},
		{"招待_復号できない", queue.TaskEmailCompanyInvite, `{"company_user_id":1,"sealed":"not-sealed"}`},
		{"再設定_復号できない", queue.TaskEmailCompanyPasswordReset, `{"company_user_id":1,"sealed":"bm90LXNlYWxlZA=="}`},
		{"スカウト_JSONでない", queue.TaskEmailScoutOffer, "x"},
		{"スカウト_復号できない", queue.TaskEmailScoutOffer, `{"scout_id":1,"user_id":2,"sealed":""}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := queue.CompanyEmailHandlerForTest(tc.typ, stub, stub)
			err := h.ProcessTask(context.Background(), asynq.NewTask(tc.typ, []byte(tc.payload)))
			if !errors.Is(err, asynq.SkipRetry) {
				t.Fatalf("err=%v, want SkipRetry", err)
			}
		})
	}
	if calls := stub.snapshot(); len(calls) != 0 {
		t.Fatalf("壊れたペイロードで送信が呼ばれた: %+v", calls)
	}
}

// pendingPayload は投入済みジョブのペイロードを取り出す（sealed の付け替えを試すため）。
func pendingPayload(t *testing.T, rdb *redis.Client, taskType string) []byte {
	t.Helper()
	inspector := asynq.NewInspector(queue.RedisOptFromClient(rdb))
	defer inspector.Close()
	tasks, err := inspector.ListPendingTasks(queue.QueueCritical)
	if err != nil {
		t.Fatal(err)
	}
	for _, tk := range tasks {
		if tk.Type == taskType {
			return tk.Payload
		}
	}
	t.Fatalf("%s が見つからない", taskType)
	return nil
}

func TestCompanyEmailHandlers_sealedを別のIDや種別へ付け替えると復号できない(t *testing.T) {
	rdb := companyEmailRedis(t)
	c := queue.NewClient(rdb)
	t.Cleanup(func() { _ = c.Close() })
	enqueueAllCompanyEmails(t, c)

	var invite queue.CompanyEmailPayload
	if err := json.Unmarshal(pendingPayload(t, rdb, queue.TaskEmailCompanyInvite), &invite); err != nil {
		t.Fatal(err)
	}
	var scout queue.ScoutOfferPayload
	if err := json.Unmarshal(pendingPayload(t, rdb, queue.TaskEmailScoutOffer), &scout); err != nil {
		t.Fatal(err)
	}
	mustJSON := func(v any) []byte {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	stub := &stubCompanyEmail{}
	cases := []struct {
		name    string
		typ     string
		payload []byte
	}{
		{"招待を別の担当者IDへ", queue.TaskEmailCompanyInvite, mustJSON(queue.CompanyEmailPayload{CompanyUserID: 99, Sealed: invite.Sealed})},
		{"招待を再設定の種別へ", queue.TaskEmailCompanyPasswordReset, mustJSON(invite)},
		{"スカウトを別のスカウトIDへ", queue.TaskEmailScoutOffer, mustJSON(queue.ScoutOfferPayload{ScoutID: 99, UserID: scout.UserID, Sealed: scout.Sealed})},
		{"スカウトを別の学生IDへ", queue.TaskEmailScoutOffer, mustJSON(queue.ScoutOfferPayload{ScoutID: scout.ScoutID, UserID: 99, Sealed: scout.Sealed})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := queue.CompanyEmailHandlerForTest(tc.typ, stub, stub)
			err := h.ProcessTask(context.Background(), asynq.NewTask(tc.typ, tc.payload))
			if !errors.Is(err, asynq.SkipRetry) {
				t.Fatalf("err=%v, want SkipRetry", err)
			}
		})
	}
	if calls := stub.snapshot(); len(calls) != 0 {
		t.Fatalf("付け替えたペイロードで送信が呼ばれた: %+v", calls)
	}

	// 元のペイロードはそのまま送れる（付け替えだけが弾かれる）。
	h := queue.CompanyEmailHandlerForTest(queue.TaskEmailCompanyInvite, stub, stub)
	if err := h.ProcessTask(context.Background(), asynq.NewTask(queue.TaskEmailCompanyInvite, mustJSON(invite))); err != nil {
		t.Fatalf("元のペイロード: %v", err)
	}
}

// failingTransport は宛先入りのエラー文を返すメール基盤を真似る。
type failingTransport struct{}

func (failingTransport) DeliverCompanyInvite(context.Context, uint, string) error {
	return errors.New("550 mailbox unavailable: taro.yamada@example.com")
}

func (failingTransport) DeliverCompanyPasswordReset(context.Context, uint, string) error {
	return errors.New("resend send failed: invalid `to` field hanako@example.co.jp")
}

func (failingTransport) DeliverScoutOffer(context.Context, uint, uint, string) error {
	return errors.New("smtp send failed: 550 <student+tag@example.ac.jp> rejected")
}

func TestCompanyEmailHandlers_送信エラーに宛先を残さない(t *testing.T) {
	rdb := companyEmailRedis(t)
	c := queue.NewClient(rdb)
	t.Cleanup(func() { _ = c.Close() })
	enqueueAllCompanyEmails(t, c)

	cases := []struct {
		typ  string
		addr string
	}{
		{queue.TaskEmailCompanyInvite, "taro.yamada@example.com"},
		{queue.TaskEmailCompanyPasswordReset, "hanako@example.co.jp"},
		{queue.TaskEmailScoutOffer, "student+tag@example.ac.jp"},
	}
	for _, tc := range cases {
		t.Run(tc.typ, func(t *testing.T) {
			h := queue.CompanyEmailHandlerForTest(tc.typ, failingTransport{}, failingTransport{})
			err := h.ProcessTask(context.Background(), asynq.NewTask(tc.typ, pendingPayload(t, rdb, tc.typ)))
			if err == nil {
				t.Fatal("送信失敗なのに nil（再試行されない）")
			}
			if errors.Is(err, asynq.SkipRetry) {
				t.Fatal("送信失敗は再試行させる")
			}
			if strings.Contains(err.Error(), tc.addr) {
				t.Fatalf("エラー文に宛先が残る（Redis の ErrorMsg とログに出る）: %q", err.Error())
			}
		})
	}
}

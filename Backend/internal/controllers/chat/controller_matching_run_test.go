package chat

// バックグラウンドマッチングの打ち切りと多重実行防止のテスト（Issue #1167）
// 実行: cd Backend && go test ./internal/controllers/... -run TestRunBackgroundMatching -v

import (
	"Backend/internal/jobpref"
	"Backend/internal/models"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"Backend/internal/services/costs"
	"Backend/internal/services/matching"
	"Backend/internal/usagectx"
)

// stubMatchingService は CalculateMatching の呼び出しを記録する。
// block が非nilなら、その channel が閉じるまで計算中として振る舞う。
type stubMatchingService struct {
	calls   atomic.Int32
	entered chan struct{}
	block   chan struct{}
	mu      sync.Mutex
	lastCtx context.Context
}

func (s *stubMatchingService) CalculateMatching(ctx context.Context, userID uint, sessionID string) error {
	s.calls.Add(1)
	s.mu.Lock()
	s.lastCtx = ctx
	s.mu.Unlock()
	if s.entered != nil {
		select {
		case s.entered <- struct{}{}:
		default:
		}
	}
	if s.block != nil {
		<-s.block
	}
	return nil
}

func (s *stubMatchingService) GetTopMatchesByScore(context.Context, uint, string, int) ([]*models.UserCompanyMatch, error) {
	return nil, nil
}
func (s *stubMatchingService) GetTopMatches(context.Context, uint, string, int) ([]*models.UserCompanyMatch, error) {
	return nil, nil
}
func (s *stubMatchingService) ToggleFavorite(uint, uint) error                     { return nil }
func (s *stubMatchingService) SetFavorite(context.Context, uint, uint, bool) error { return nil }
func (s *stubMatchingService) ListFavoriteCompanies(context.Context, uint, int, int) ([]*models.UserCompanyMatch, int, []uint, error) {
	return nil, 0, nil, nil
}
func (s *stubMatchingService) UnfavoriteCompany(context.Context, uint, uint) error { return nil }
func (s *stubMatchingService) GetDiagnostics(uint, string) (*matching.MatchingDiagnostics, error) {
	return nil, nil
}

func (s *stubMatchingService) ReasonScores(_ uint, scores []models.UserWeightScore) []models.UserWeightScore {
	return scores
}

func (s *stubMatchingService) GetAxisBreakdown(uint, uint) (*matching.AxisBreakdown, error) {
	return nil, nil
}
func (s *stubMatchingService) GetMyAxisScores(uint, string) ([]matching.MyAxisScore, error) {
	return nil, nil
}
func (s *stubMatchingService) SessionPreference(context.Context, uint, string) (jobpref.Preference, bool) {
	return jobpref.Preference{}, false
}

// TestRunBackgroundMatching_SkipsWhileRunning は実行中の同一セッションが
// 多重に計算されないことを検証する（#1167 の核心）。
func TestRunBackgroundMatching_SkipsWhileRunning(t *testing.T) {
	stub := &stubMatchingService{entered: make(chan struct{}, 1), block: make(chan struct{})}
	c := &ChatController{matchingService: stub}

	done := make(chan struct{})
	go func() {
		defer close(done)
		c.runBackgroundMatching(1, "session-1")
	}()

	// 1本目が計算に入るまで待つ
	select {
	case <-stub.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("1本目が CalculateMatching に入らなかった")
	}

	// 実行中の2本目は即座に戻るべき。
	// 多重起動すると block で止まるため、直接呼ばずに時間で判定する（CI を10分ハングさせない）。
	second := make(chan struct{})
	go func() {
		defer close(second)
		c.runBackgroundMatching(1, "session-1")
	}()
	select {
	case <-second:
	case <-time.After(2 * time.Second):
		t.Fatal("実行中の2本目が戻らない（多重起動して計算に入っている）")
	}
	if got := stub.calls.Load(); got != 1 {
		t.Errorf("実行中に多重起動した: CalculateMatching 呼び出し回数=%d, want 1", got)
	}

	close(stub.block)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("1本目が終了しなかった")
	}

	// 捨てた2本目の分が完了後に1回だけ再実行される。それも終われば実行中フラグが解放され、次の計算が走る
	deadline := time.Now().Add(3 * time.Second)
	for (stub.calls.Load() < 2 || c.isMatchingRunning("session-1")) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	c.runBackgroundMatching(1, "session-1")
	if got := stub.calls.Load(); got != 3 {
		t.Errorf("完了後に実行中フラグが残っている: 呼び出し回数=%d, want 3", got)
	}
}

// TestRunBackgroundMatching_DifferentSessionsRunConcurrently は
// 実行中フラグがセッション単位であることを検証する。
func TestRunBackgroundMatching_DifferentSessionsRunConcurrently(t *testing.T) {
	stub := &stubMatchingService{entered: make(chan struct{}, 2), block: make(chan struct{})}
	c := &ChatController{matchingService: stub}

	go c.runBackgroundMatching(1, "session-a")
	select {
	case <-stub.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("session-a が計算に入らなかった")
	}

	go c.runBackgroundMatching(2, "session-b")
	select {
	case <-stub.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("session-b が session-a に巻き込まれてブロックされた")
	}

	if got := stub.calls.Load(); got != 2 {
		t.Errorf("呼び出し回数=%d, want 2", got)
	}
	close(stub.block)
}

// TestRunBackgroundMatching_PassesDeadline は計算に打ち切り期限付きの ctx が
// 渡ることを検証する（context.Background() のままだと無期限に滞留する）。
func TestRunBackgroundMatching_PassesDeadline(t *testing.T) {
	stub := &stubMatchingService{}
	c := &ChatController{matchingService: stub}

	c.runBackgroundMatching(1, "session-deadline")

	stub.mu.Lock()
	ctx := stub.lastCtx
	stub.mu.Unlock()
	if ctx == nil {
		t.Fatal("CalculateMatching が呼ばれていない")
	}

	deadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("期限の無い context が渡っている（打ち切りが効かない）")
	}
	remaining := time.Until(deadline)
	if remaining <= 0 || remaining > matchingRunTimeout {
		t.Errorf("期限が不正: remaining=%s, want (0, %s]", remaining, matchingRunTimeout)
	}
}

type exceededBudget struct{}

func (exceededBudget) Status(context.Context, uint) (costs.AIBudgetStatus, error) {
	return costs.AIBudgetStatus{Allowed: false}, nil
}

// バックグラウンドのマッチングにも予算判定が載る。リクエストの context から切り離して
// 走るので、載せないと上限を超えた利用者にも AI 理由の費用がかかる（#1776）。
func TestRunBackgroundMatching_CarriesAIBudgetCheck(t *testing.T) {
	stub := &stubMatchingService{}
	c := &ChatController{matchingService: stub}
	c.SetAIBudget(exceededBudget{})
	c.runBackgroundMatching(1, "session-budget")

	stub.mu.Lock()
	ctx := stub.lastCtx
	stub.mu.Unlock()
	if err := usagectx.CheckAIBudget(ctx); !errors.Is(err, usagectx.ErrAIBudgetExceeded) {
		t.Fatalf("CheckAIBudget = %v, want exceeded", err)
	}
	if userID, _ := usagectx.Actor(ctx); userID == nil || *userID != 1 {
		t.Fatalf("actor = %v", userID)
	}
}

// TestRunBackgroundMatching_RerunsOnceAfterSkipped は、実行中に捨てた要求があれば完了後に1回だけ再実行することを検証する
// （捨てた分の最新メッセージを反映する。3回投げても再実行は1回）。
func TestRunBackgroundMatching_RerunsOnceAfterSkipped(t *testing.T) {
	stub := &stubMatchingService{entered: make(chan struct{}, 1), block: make(chan struct{})}
	c := &ChatController{matchingService: stub}

	done := make(chan struct{})
	go func() {
		defer close(done)
		c.runBackgroundMatching(1, "session-rerun")
	}()
	select {
	case <-stub.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("1本目が CalculateMatching に入らなかった")
	}
	c.runBackgroundMatching(1, "session-rerun")
	c.runBackgroundMatching(1, "session-rerun")
	close(stub.block)
	<-done

	deadline := time.Now().Add(3 * time.Second)
	for stub.calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond) // 再実行が重ねて走らないことも見る
	if got := stub.calls.Load(); got != 2 {
		t.Errorf("捨てた要求の再実行は1回: CalculateMatching 呼び出し回数=%d, want 2", got)
	}
}

func (c *ChatController) isMatchingRunning(sessionID string) bool {
	c.matchingMu.Lock()
	defer c.matchingMu.Unlock()
	_, ok := c.matchingRunning[sessionID]
	return ok
}

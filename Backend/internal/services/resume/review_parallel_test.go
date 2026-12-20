package resume

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"Backend/internal/models"
	"Backend/internal/openai"
)

// レポートの中継と採点を同時に走らせる（SOCAIAGENT-1025）。データはすべて合成。

// 採点の入力に RAG レポートが混ざっていないことを見分けるための目印
const parallelReportMarker = "合成レポート本文ZQX"

// countingBriefReader は FindByName の呼び出し回数を数える（brief の取得が1回であることの確認用）。
type countingBriefReader struct {
	briefReaderStub
	mu    sync.Mutex
	finds int
}

func (c *countingBriefReader) FindByName(name string) (*models.Company, error) {
	c.mu.Lock()
	c.finds++
	c.mu.Unlock()
	return c.briefReaderStub.FindByName(name)
}

func (c *countingBriefReader) findCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.finds
}

// parallelAI は Responses API のスタブ。delay 待ってから body を返し、受け取った本文を記録する。
// delay の間にリクエストが切られたら何も返さない。
type parallelAI struct {
	mu       sync.Mutex
	requests []string
}

func (a *parallelAI) recorded() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.requests...)
}

func newParallelService(t *testing.T, aiDelay time.Duration, aiBody string) (*ResumeService, *parallelAI, *countingBriefReader) {
	t.Helper()
	ai := &parallelAI{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ai.mu.Lock()
		ai.requests = append(ai.requests, string(body))
		ai.mu.Unlock()
		select {
		case <-time.After(aiDelay):
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write([]byte(aiBody))
	}))
	t.Cleanup(srv.Close)
	reader := &countingBriefReader{briefReaderStub: briefReaderStub{
		company: &models.Company{ID: 7, IsActive: true, Name: "株式会社テスト", Industry: "情報通信業"},
		profile: &models.CompanyWeightProfile{CompanyID: 7, LeadershipOrientation: 90, TechnicalOrientation: 80},
	}}
	svc := NewResumeService(&resumeRepoStub{}, t.TempDir(), openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"))
	svc.SetCompanyRepo(reader)
	return svc, ai, reader
}

var parallelScores = map[string]int{"specificity": 3, "achievement": 3, "role_fit": 3, "completeness": 3, "readability": 3}

func TestStreamReportAndScore(t *testing.T) {
	tests := []struct {
		name    string
		rag     func(w http.ResponseWriter, r *http.Request)
		aiValid bool
		// 期待
		wantErr        bool
		wantInBody     []string
		wantRAGContext bool // RAG に brief が渡ること
	}{
		{
			name: "両方成功",
			rag: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				writeSSE(w, `{"type":"chunk","text":"`+parallelReportMarker+`"}`)
				writeSSE(w, `{"type":"done"}`)
			},
			aiValid:        true,
			wantInBody:     []string{parallelReportMarker},
			wantRAGContext: true,
		},
		{
			name: "RAG が失敗しても採点は brief だけで成功する",
			rag: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
			},
			aiValid: true,
		},
		{
			name: "RAG が途中で切れたら打ち切りの一文を出して採点は成功する",
			rag: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				writeSSE(w, `{"type":"chunk","text":"`+parallelReportMarker+`"}`)
				<-r.Context().Done() // 無通信の上限（1秒）で切られる
			},
			aiValid:    true,
			wantInBody: []string{parallelReportMarker, "途中で打ち切られました"},
		},
		{
			name: "採点が先に失敗してもレポートは最後まで流してからエラーを返す",
			rag: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				writeSSE(w, `{"type":"chunk","text":"前半"}`)
				time.Sleep(300 * time.Millisecond) // 採点の失敗より後に続きを送る
				writeSSE(w, `{"type":"chunk","text":"後半"}`)
				writeSSE(w, `{"type":"done"}`)
			},
			aiValid:    false,
			wantErr:    true,
			wantInBody: []string{"前半", "後半"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var ragContext string
			var ragMu sync.Mutex
			newRAGStreamServer(t, func(w http.ResponseWriter, r *http.Request) {
				var req ragReviewRequest
				_ = json.NewDecoder(r.Body).Decode(&req)
				ragMu.Lock()
				ragContext = req.CompanyContext
				ragMu.Unlock()
				tt.rag(w, r)
			})
			aiOut := reviewJSON(t, parallelScores)
			if !tt.aiValid {
				aiOut = "JSONではない応答"
			}
			svc, ai, reader := newParallelService(t, 0, responsesBody(t, aiOut, ""))
			rec := httptest.NewRecorder()

			review, items, err := svc.streamReportAndScore(context.Background(), rec, maskedForTest(t, reviewBlocks()), "本文", "株式会社テスト", "エンジニア", candidateTypeNewGrad, 0)

			if tt.wantErr {
				if err == nil {
					t.Fatal("採点の失敗がエラーとして返っていない")
				}
			} else {
				if err != nil {
					t.Fatalf("err = %v", err)
				}
				if review == nil || review.Score == nil || len(items) != 3 {
					t.Fatalf("採点の結果が返っていない: review=%+v items=%d", review, len(items))
				}
			}
			body := rec.Body.String()
			for _, want := range tt.wantInBody {
				if !strings.Contains(body, want) {
					t.Errorf("画面へ %q が送られていない:\n%s", want, body)
				}
			}
			reqs := ai.recorded()
			if len(reqs) == 0 {
				t.Fatal("採点が呼ばれていない")
			}
			for _, req := range reqs {
				if strings.Contains(req, parallelReportMarker) {
					t.Fatal("採点の入力に RAG レポートが含まれている")
				}
				if !strings.Contains(req, "重視傾向") {
					t.Fatal("採点の入力に企業 brief（重視傾向）が含まれていない")
				}
			}
			if got := reader.findCount(); got != 1 {
				t.Fatalf("brief の取得回数 = %d, want 1", got)
			}
			ragMu.Lock()
			defer ragMu.Unlock()
			if tt.wantRAGContext && !strings.Contains(ragContext, "重視傾向") {
				t.Fatalf("RAG に先に引いた brief が渡っていない: %q", ragContext)
			}
		})
	}
}

// レポートと採点を同時に走らせるので、全体は2つの待ちの足し算にならない。
func TestStreamReportAndScore_RunsConcurrently(t *testing.T) {
	const wait = 300 * time.Millisecond
	newRAGStreamServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		time.Sleep(wait)
		writeSSE(w, `{"type":"chunk","text":"レポート"}`)
		writeSSE(w, `{"type":"done"}`)
	})
	svc, ai, _ := newParallelService(t, wait, responsesBody(t, reviewJSON(t, parallelScores), ""))

	started := time.Now()
	_, _, err := svc.streamReportAndScore(context.Background(), httptest.NewRecorder(), maskedForTest(t, reviewBlocks()), "本文", "株式会社テスト", "エンジニア", candidateTypeNewGrad, 0)
	elapsed := time.Since(started)

	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if elapsed >= 2*wait {
		t.Fatalf("直列に走っている: %s（同時なら %s 程度）", elapsed, wait)
	}
	// 採点は1回だけ（同時に走らせても、やり直しや二重起動で呼び出しが増えない）
	if got := len(ai.recorded()); got != 1 {
		t.Fatalf("採点の呼び出し回数 = %d, want 1", got)
	}
}

// 学生がページを離れたら（ctx キャンセル）、関数は戻り、採点の goroutine も残らない。
func TestStreamReportAndScore_CancelReturnsWithoutLeak(t *testing.T) {
	newRAGStreamServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSE(w, `{"type":"chunk","text":"前半"}`)
		<-r.Context().Done()
	})
	// 採点は十分長く待たせる（キャンセルでしか戻らない）
	svc, _, _ := newParallelService(t, time.Minute, responsesBody(t, reviewJSON(t, parallelScores), ""))
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)

	started := time.Now()
	_, _, err := svc.streamReportAndScore(ctx, httptest.NewRecorder(), maskedForTest(t, reviewBlocks()), "本文", "株式会社テスト", "エンジニア", candidateTypeNewGrad, 0)

	if err == nil {
		t.Fatal("キャンセルしたのにエラーにならない")
	}
	// 無通信の上限（1秒）より前に戻ること
	if elapsed := time.Since(started); elapsed > 900*time.Millisecond {
		t.Fatalf("キャンセルから戻るまでが長い: %s", elapsed)
	}
	// 数の差では1本の取り残しを見逃すので、採点の goroutine そのものが残っていないかをスタックで見る
	deadline := time.Now().Add(3 * time.Second)
	for scoreGoroutineAlive() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if scoreGoroutineAlive() {
		t.Fatal("キャンセル後も採点の goroutine（goScore）が残っている")
	}
}

// scoreGoroutineAlive は goScore が起動した goroutine が生きているかを返す。
func scoreGoroutineAlive() bool {
	buf := make([]byte, 1<<20)
	return strings.Contains(string(buf[:runtime.Stack(buf, true)]), "resume.goScore.func")
}

// 採点の goroutine が panic してもプロセスを落とさず、エラーとして受け取れる。
func TestGoScore_RecoversPanic(t *testing.T) {
	res := <-goScore(func() (*models.ResumeReview, []models.ResumeReviewItem, error) {
		panic("合成の panic")
	})
	if res.err == nil || res.review != nil {
		t.Fatalf("panic がエラーになっていない: %+v", res)
	}
	want := errors.New("x")
	res = <-goScore(func() (*models.ResumeReview, []models.ResumeReviewItem, error) { return nil, nil, want })
	if !errors.Is(res.err, want) {
		t.Fatalf("採点のエラーがそのまま返っていない: %v", res.err)
	}
}

// 非ストリーム経路は今までどおり「brief + RAG レポート」で採点し、brief の取得は1回だけ。
func TestBuildResumeReviewWithAI_KeepsBriefAndReport(t *testing.T) {
	var ragContext string
	newRAGStreamServer(t, func(w http.ResponseWriter, r *http.Request) {
		var req ragReviewRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		ragContext = req.CompanyContext
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"report":"` + parallelReportMarker + `"}`))
	})
	svc, ai, reader := newParallelService(t, 0, responsesBody(t, reviewJSON(t, parallelScores), ""))

	_, items, err := svc.buildResumeReviewWithAI(context.Background(), maskedForTest(t, reviewBlocks()), "株式会社テスト", "エンジニア", candidateTypeNewGrad, 0)

	if err != nil || len(items) != 3 {
		t.Fatalf("items=%d err=%v", len(items), err)
	}
	reqs := ai.recorded()
	if len(reqs) == 0 || !strings.Contains(reqs[0], parallelReportMarker) || !strings.Contains(reqs[0], "重視傾向") {
		t.Fatal("採点の入力が「brief + RAG レポート」になっていない")
	}
	if !strings.Contains(ragContext, "重視傾向") {
		t.Fatalf("RAG に brief が渡っていない: %q", ragContext)
	}
	if got := reader.findCount(); got != 1 {
		t.Fatalf("brief の取得回数 = %d, want 1", got)
	}
}

package resume

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Backend/internal/openai"
)

// SOCAIAGENT-1026: スコアと総評を、指摘の生成を待たずに先に出す。

// earlyScoreMarker は先出し用プロンプトにだけ入る語（スタブが呼び分ける目印）。
const earlyScoreMarker = "採点と要約だけ"

// newEarlyScoreService は、先出し用の呼び出しと本体の呼び出しを本文で見分けて返すスタブ。
// holdFull を渡すと、本体の応答はそれが閉じるまで返さない（先出しが先に届くことの検証用）。
func newEarlyScoreService(t *testing.T, earlyBody, fullBody string, holdFull <-chan struct{}) *ResumeService {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), earlyScoreMarker) {
			_, _ = w.Write([]byte(earlyBody))
			return
		}
		if holdFull != nil {
			select {
			case <-holdFull:
			case <-r.Context().Done():
				return
			}
		}
		_, _ = w.Write([]byte(fullBody))
	}))
	t.Cleanup(srv.Close)
	return NewResumeService(&resumeRepoStub{}, t.TempDir(), openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"))
}

func earlyJSON(t *testing.T, scores map[string]int, summary string) string {
	t.Helper()
	encoded, err := json.Marshal(map[string]any{"scores": scores, "summary": summary})
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func TestBuildReviewWithEarlyScore(t *testing.T) {
	good := rubricScores(5, 4, 4, 5, 4) // 新卒で 90 点

	tests := []struct {
		name        string
		early       string
		fullScores  map[string]int
		wantEarly   bool
		wantSummary string
	}{
		{
			name:        "先出しを受け取り、最終のスコア・総評も先出しと同じになる",
			early:       responsesBody(t, earlyJSON(t, good, "先出しの総評"), ""),
			fullScores:  rubricScores(1, 1, 1, 1, 1), // 本体が別の点でも、利用者に見せた点を最終に使う
			wantEarly:   true,
			wantSummary: "先出しの総評",
		},
		{
			name:        "先出しがルーブリック違反なら出さず、本体の結果を使う",
			early:       responsesBody(t, earlyJSON(t, map[string]int{"specificity": 4}, "x"), ""),
			fullScores:  good,
			wantSummary: "確認しました",
		},
		{
			name:        "先出しが壊れた応答でも本体の結果で完了する",
			early:       responsesBody(t, "not json", ""),
			fullScores:  good,
			wantSummary: "確認しました",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			full := responsesBody(t, reviewJSON(t, tt.fullScores), "")
			// 先出しが届く場合は、届くまで本体を止める。先出しが本体より先に出ることの検証になる
			var hold chan struct{}
			if tt.wantEarly {
				hold = make(chan struct{})
			}
			svc := newEarlyScoreService(t, tt.early, full, hold)

			var got *earlyScore
			onEarly := func(e *earlyScore) {
				got = e
				close(hold)
			}
			done := make(chan struct{})
			var scoreGot *int
			var summaryGot string
			var itemsLen int
			var err error
			go func() {
				defer close(done)
				review, items, e := svc.buildReviewWithEarlyScore(context.Background(), maskedForTest(t, reviewBlocks()), "", "エンジニア", candidateTypeNewGrad, "", onEarly)
				err = e
				if review != nil {
					scoreGot, summaryGot = review.Score, review.Summary
				}
				itemsLen = len(items)
			}()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("完了しない（先出しが本体より先に届いていない）")
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if (got != nil) != tt.wantEarly {
				t.Fatalf("先出し = %v, want %v", got != nil, tt.wantEarly)
			}
			if itemsLen == 0 {
				t.Fatal("指摘が無い")
			}
			if scoreGot == nil || *scoreGot != 90 {
				t.Errorf("Score = %v, want 90", scoreGot)
			}
			if summaryGot != tt.wantSummary {
				t.Errorf("Summary = %q, want %q", summaryGot, tt.wantSummary)
			}
			if tt.wantEarly && (got.Overall != 90 || got.Summary != tt.wantSummary) {
				t.Errorf("先出し = %+v, 最終と一致しない", got)
			}
		})
	}
}

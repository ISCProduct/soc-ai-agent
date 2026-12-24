package resume

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"Backend/internal/openai"
)

// SOCAIAGENT-1026: 1回の採点呼び出しをストリームで受け、先頭の scores と summary が読めた時点で先出しする。

func TestExtractLeadingScoreSummary(t *testing.T) {
	tests := []struct {
		name        string
		acc         string
		wantOK      bool
		wantSummary string
	}{
		{"scoresの途中", `{"scores":{"specificity":4,"ach`, false, ""},
		{"summaryの途中", `{"scores":{"specificity":4},"summary":"総評の途`, false, ""},
		{"両方読めた(itemsの途中)", `{"scores":{"specificity":4},"summary":"総評","items":[{"quote":"a`, true, "総評"},
		{"キー順が逆", `{"summary":"総評","scores":{"specificity":4},"items":[`, true, "総評"},
		{"itemsが先なら出さない", `{"items":[{"quote":"a"}],"scores":{"specificity":4},"summary":"総評"}`, false, ""},
		{"エスケープ入りsummary", `{"scores":{"specificity":4},"summary":"「a」\"b\"\n次","items":[`, true, "「a」\"b\"\n次"},
		{"壊れたJSON", `not json`, false, ""},
		{"空", ``, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scores, summary, ok := extractLeadingScoreSummary(tt.acc)
			if ok != tt.wantOK || summary != tt.wantSummary {
				t.Fatalf("ok=%v summary=%q, want ok=%v summary=%q", ok, summary, tt.wantOK, tt.wantSummary)
			}
			if ok && scores["specificity"] != 4 {
				t.Errorf("scores=%v", scores)
			}
		})
	}
}

// streamStub は stream:true の呼び出しと非ストリームの呼び出しを見分けて応答する。
type streamStub struct {
	stream func(w http.ResponseWriter, flush func())
	plain  func(w http.ResponseWriter)
	// plainCalls は非ストリームで呼ばれた回数。
	plainCalls atomic.Int32
}

func (s *streamStub) service(t *testing.T) *ResumeService {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &req)
		if v, _ := req["stream"].(bool); v {
			w.Header().Set("Content-Type", "text/event-stream")
			s.stream(w, func() { w.(http.Flusher).Flush() })
			return
		}
		s.plainCalls.Add(1)
		s.plain(w)
	}))
	t.Cleanup(srv.Close)
	return NewResumeService(&resumeRepoStub{}, t.TempDir(), openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"))
}

func deltaEvent(d string) string {
	b, _ := json.Marshal(map[string]any{"type": "response.output_text.delta", "delta": d})
	return fmt.Sprintf("event: response.output_text.delta\ndata: %s\n\n", b)
}

const doneEvent = "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{}}\n\n"
const truncatedEvent = "event: response.incomplete\ndata: {\"type\":\"response.incomplete\",\"response\":{\"incomplete_details\":{\"reason\":\"max_output_tokens\"}}}\n\n"

// splitAfterSummary は全文を「scores と summary まで」と「残り」に分ける。
func splitAfterSummary(full string) (head, tail string) {
	i := strings.Index(full, `"items"`)
	return full[:i], full[i:]
}

// orderedReviewJSON は scores → summary → items の順で出す（AI の出力順）。
func orderedReviewJSON(t *testing.T, scores map[string]int, summary string) string {
	t.Helper()
	sc, _ := json.Marshal(scores)
	items := make([]string, 0, 3)
	for _, q := range blockTexts[:3] {
		qb, _ := json.Marshal(q)
		items = append(items, fmt.Sprintf(`{"quote":%s,"message":"指摘","suggestion":"改善案","severity":"info"}`, qb))
	}
	sb, _ := json.Marshal(summary)
	return fmt.Sprintf(`{"scores":%s,"summary":%s,"items":[%s]}`, sc, sb, strings.Join(items, ","))
}

func runStream(t *testing.T, svc *ResumeService) (partials []partialReview, score *int, summary string, err error) {
	t.Helper()
	review, items, err := svc.buildReviewScoreItemsStream(context.Background(), maskedForTest(t, reviewBlocks()), "", "エンジニア", candidateTypeNewGrad, "", func(p partialReview) {
		partials = append(partials, p)
	})
	if err == nil {
		if len(items) == 0 {
			t.Fatal("指摘が無い")
		}
		score, summary = review.Score, review.Summary
	}
	return
}

func TestBuildReviewScoreItemsStream(t *testing.T) {
	good := rubricScores(5, 4, 4, 5, 4) // 新卒で 90 点
	other := rubricScores(1, 1, 1, 1, 1)

	t.Run("partialは指摘より前に1回だけ出て、最終値と一致する", func(t *testing.T) {
		full := orderedReviewJSON(t, good, "先出しの総評")
		head, tail := splitAfterSummary(full)
		hold := make(chan struct{})
		stub := &streamStub{stream: func(w http.ResponseWriter, flush func()) {
			_, _ = io.WriteString(w, deltaEvent(head))
			flush()
			select { // partial が先に届くまで指摘を送らない
			case <-hold:
			case <-time.After(5 * time.Second):
			}
			_, _ = io.WriteString(w, deltaEvent(tail))
			_, _ = io.WriteString(w, doneEvent)
		}}
		svc := stub.service(t)
		var partials []partialReview
		review, _, err := svc.buildReviewScoreItemsStream(context.Background(), maskedForTest(t, reviewBlocks()), "", "エンジニア", candidateTypeNewGrad, "", func(p partialReview) {
			partials = append(partials, p)
			close(hold)
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(partials) != 1 || partials[0].Score != 90 || partials[0].Summary != "先出しの総評" || partials[0].ItemScoresJSON == "" {
			t.Fatalf("partials=%+v", partials)
		}
		if review.Score == nil || *review.Score != 90 || review.Summary != "先出しの総評" || review.ItemScoresJSON == nil || *review.ItemScoresJSON != partials[0].ItemScoresJSON {
			t.Errorf("最終値が partial と一致しない: %+v", review)
		}
	})

	t.Run("途中で切れて倍枠でやり直しても、最終値はpartialのまま", func(t *testing.T) {
		head, _ := splitAfterSummary(orderedReviewJSON(t, good, "先出しの総評"))
		stub := &streamStub{
			stream: func(w http.ResponseWriter, flush func()) {
				_, _ = io.WriteString(w, deltaEvent(head))
				_, _ = io.WriteString(w, truncatedEvent)
			},
			plain: func(w http.ResponseWriter) {
				_, _ = io.WriteString(w, responsesBody(t, orderedReviewJSON(t, other, "別の総評"), ""))
			},
		}
		partials, score, summary, err := runStream(t, stub.service(t))
		if err != nil {
			t.Fatal(err)
		}
		if len(partials) != 1 || score == nil || *score != 90 || summary != "先出しの総評" {
			t.Errorf("partials=%d score=%v summary=%q", len(partials), score, summary)
		}
	})

	t.Run("partial後にストリームが切れて呼び直しても、最終値はpartialのまま", func(t *testing.T) {
		head, _ := splitAfterSummary(orderedReviewJSON(t, good, "先出しの総評"))
		stub := &streamStub{
			stream: func(w http.ResponseWriter, flush func()) {
				_, _ = io.WriteString(w, deltaEvent(head))
				flush() // completed を送らずに切る
			},
			plain: func(w http.ResponseWriter) {
				_, _ = io.WriteString(w, responsesBody(t, orderedReviewJSON(t, other, "別の総評"), ""))
			},
		}
		partials, score, summary, err := runStream(t, stub.service(t))
		if err != nil {
			t.Fatal(err)
		}
		if len(partials) != 1 || score == nil || *score != 90 || summary != "先出しの総評" {
			t.Errorf("partials=%d score=%v summary=%q", len(partials), score, summary)
		}
	})

	t.Run("ルーブリック違反ではpartialを出さない", func(t *testing.T) {
		full := orderedReviewJSON(t, map[string]int{"specificity": 4}, "違反")
		stub := &streamStub{
			stream: func(w http.ResponseWriter, flush func()) {
				_, _ = io.WriteString(w, deltaEvent(full))
				_, _ = io.WriteString(w, doneEvent)
			},
			plain: func(w http.ResponseWriter) {
				_, _ = io.WriteString(w, responsesBody(t, orderedReviewJSON(t, good, "作り直し"), ""))
			},
		}
		partials, score, _, err := runStream(t, stub.service(t))
		if err != nil {
			t.Fatal(err)
		}
		if len(partials) != 0 {
			t.Errorf("partial が出た: %+v", partials)
		}
		if score == nil || *score != 90 {
			t.Errorf("作り直しのスコアを使うはず: %v", score)
		}
	})

	t.Run("itemsが先に来たらpartialなし", func(t *testing.T) {
		items := reviewJSON(t, good) // encoding/json は map のキー順で items が scores より後ろ…
		// items を先頭に置いた全文を手で組む
		i := strings.Index(items, `"items"`)
		itemsFirst := `{` + items[i:len(items)-1] + `,"scores":{"specificity":5,"achievement":4,"role_fit":4,"completeness":5,"readability":4},"summary":"総評"}`
		stub := &streamStub{stream: func(w http.ResponseWriter, flush func()) {
			_, _ = io.WriteString(w, deltaEvent(itemsFirst))
			_, _ = io.WriteString(w, doneEvent)
		}}
		partials, score, _, err := runStream(t, stub.service(t))
		if err != nil {
			t.Fatal(err)
		}
		if len(partials) != 0 || score == nil || *score != 90 {
			t.Errorf("partials=%d score=%v", len(partials), score)
		}
	})

	t.Run("ストリーム失敗は非ストリームに切り替わり、partialなしで完了する", func(t *testing.T) {
		stub := &streamStub{
			stream: func(w http.ResponseWriter, flush func()) {},
			plain: func(w http.ResponseWriter) {
				_, _ = io.WriteString(w, responsesBody(t, orderedReviewJSON(t, good, "総評"), ""))
			},
		}
		// 空のストリームは失敗扱いにして呼び直す
		partials, score, _, err := runStream(t, stub.service(t))
		if err != nil {
			t.Fatal(err)
		}
		if len(partials) != 0 || score == nil || *score != 90 || stub.plainCalls.Load() != 1 {
			t.Errorf("partials=%d score=%v plain=%d", len(partials), score, stub.plainCalls.Load())
		}
	})
}

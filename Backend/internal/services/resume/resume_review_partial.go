package resume

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"
)

// partialReview は先に画面へ出すスコアと総評（SSE の partial イベントの review）。
// complete の review（models.ResumeReview）の部分集合で、未保存なので id は含めない。
type partialReview struct {
	Score          int    `json:"score"`
	ItemScoresJSON string `json:"item_scores_json"`
	Summary        string `json:"summary"`
}

// extractLeadingScoreSummary は、途中までの JSON から scores と summary を取り出す。
// 両方が読めたときだけ ok。キーの順には依存しないが、items が先に来たら出さない。
// json.Decoder で順に読むので、途中で切れた値・壊れた JSON は ok=false になる。
func extractLeadingScoreSummary(acc string) (scores map[string]int, summary string, ok bool) {
	dec := json.NewDecoder(strings.NewReader(acc))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, "", false
	}
	var gotScores, gotSummary bool
	for dec.More() {
		t, err := dec.Token()
		key, isKey := t.(string)
		if err != nil || !isKey {
			return nil, "", false
		}
		switch key {
		case "scores":
			scores = nil
			if err := dec.Decode(&scores); err != nil {
				return nil, "", false
			}
			gotScores = true
		case "summary":
			if err := dec.Decode(&summary); err != nil {
				return nil, "", false
			}
			gotSummary = true
		case "items":
			return nil, "", false
		default:
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil, "", false
			}
		}
		if gotScores && gotSummary {
			return scores, summary, true
		}
	}
	return nil, "", false
}

// partialTracker は初回のストリームの差分を溜め、先出しできる状態になったら1回だけ onPartial を呼ぶ。
// 呼び出しは1つのゴルーチンからだけ（ストリームを読むゴルーチン）。
type partialTracker struct {
	candidateType string
	onPartial     func(partialReview)
	acc           strings.Builder
	sent          bool
	// gaveUp は検証違反などで、もう先出ししないと決めたこと。
	gaveUp bool
	locked *aiReviewResponse
	p      partialReview
}

func (t *partialTracker) onDelta(d string) {
	if t.sent || t.gaveUp {
		return
	}
	t.acc.WriteString(d)
	// ponytail: 差分ごとに先頭から読み直す（本文は高々数KB）。長くなるなら続きから読む。
	scores, summary, ok := extractLeadingScoreSummary(t.acc.String())
	summary = strings.TrimSpace(summary)
	if !ok || summary == "" {
		return
	}
	overall, err := ComputeResumeOverallScore(scores, t.candidateType)
	if err != nil {
		log.Printf("resume_review: 先出しがルーブリック違反のため出さない: %v", err)
		t.gaveUp = true
		return
	}
	encoded, err := json.Marshal(scores)
	if err != nil {
		t.gaveUp = true
		return
	}
	t.sent = true
	t.locked = &aiReviewResponse{Scores: scores, Summary: summary}
	t.p = partialReview{Score: overall, ItemScoresJSON: string(encoded), Summary: summary}
	t.onPartial(t.p)
}

// lock は、先出しした値で response の scores / summary を置き換える。先出ししていなければ何もしない。
func (t *partialTracker) lock(response *aiReviewResponse) {
	if t == nil || t.locked == nil {
		return
	}
	response.Scores = t.locked.Scores
	response.Summary = t.locked.Summary
}

// lockedSSEWriter は書き込みと Flush を mutex で直列化する。1イベント = 1回の Write で送ること。
// Unwrap は持たない（flushSSE が中身を直接 Flush して、ロックを抜けないようにするため）。
type lockedSSEWriter struct {
	mu sync.Mutex
	w  http.ResponseWriter
}

func (l *lockedSSEWriter) Header() http.Header { return l.w.Header() }

func (l *lockedSSEWriter) WriteHeader(code int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.w.WriteHeader(code)
}

func (l *lockedSSEWriter) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(b)
}

func (l *lockedSSEWriter) Flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	flushSSE(l.w)
}

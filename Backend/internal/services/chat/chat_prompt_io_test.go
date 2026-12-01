package chat

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	internalOpenAI "Backend/internal/openai"
	"Backend/internal/services/shared/untrustedtest"
)

// 入力の扱い・出力の検証・ログ出力をほかの経路に揃える（SOCAIAGENT-657）。

const promptIONeedle = "回答の中の目印テキスト"

// newPromptCaptureServer は、送られたプロンプトを記録し、output を Responses の応答として返す。
func newPromptCaptureServer(t *testing.T, output string) (*internalOpenAI.Client, func() string) {
	t.Helper()
	var mu sync.Mutex
	var last string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		last = promptFromRequest(b)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		body, _ := json.Marshal(map[string]any{"output_text": output})
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return internalOpenAI.NewWithBaseURL(srv.URL, "gpt-4o-mini"), func() string {
		mu.Lock()
		defer mu.Unlock()
		return last
	}
}

// promptFromRequest はリクエストの JSON から、目印を含む最も長い文字列（プロンプト）を取り出す。
func promptFromRequest(body []byte) string {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return string(body)
	}
	var best string
	var walk func(any)
	walk = func(x any) {
		switch t := x.(type) {
		case string:
			if strings.Contains(t, promptIONeedle) && len(t) > len(best) {
				best = t
			}
		case []any:
			for _, e := range t {
				walk(e)
			}
		case map[string]any:
			for _, e := range t {
				walk(e)
			}
		}
	}
	walk(v)
	return best
}

// captureLog はテストの間だけ標準のログを取り込む。
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}

// 職種の採点: 回答は参照データとして区切って入り、スコアは 0〜100 に収まる。
func TestEvaluateJobFitScoreWithAI_WrapsAnswerAndClampsScore(t *testing.T) {
	tests := []struct {
		name  string
		score string
		want  int
	}{
		{name: "上の範囲外", score: "150", want: 100},
		{name: "下の範囲外", score: "-3", want: 0},
		{name: "範囲内", score: "50", want: 50},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, prompt := newPromptCaptureServer(t, `{"score": `+tt.score+`, "reason": "r", "matched_keywords": []}`)
			s := &ChatService{aiClient: client, jobCategoryRepo: &jobCategoryRepoMock{}}

			got, err := s.evaluateJobFitScoreWithAI(guardedCtx(), 0, "質問", "回答です。"+promptIONeedle, false)

			if err != nil {
				t.Fatal(err)
			}
			if got.Score != tt.want {
				t.Fatalf("score = %d, want %d", got.Score, tt.want)
			}
			untrustedtest.AssertInside(t, prompt(), "ユーザーの回答", promptIONeedle)
		})
	}
}

// 職種の判定: 回答は参照データとして区切って入る。読めない応答でも、応答の本文をエラーに含めない。
func TestValidateJobCategory_WrapsAnswerAndHidesResponse(t *testing.T) {
	t.Run("回答を区切って入れる", func(t *testing.T) {
		client, prompt := newPromptCaptureServer(t, `{"is_valid": false, "matched_ids": [], "needs_clarification": true, "suggested_question": "q"}`)
		v := NewJobCategoryValidator(client, &jobCategoryRepoMock{})

		if _, err := v.ValidateJobCategory(guardedCtx(), "営業です "+promptIONeedle); err != nil {
			t.Fatal(err)
		}
		untrustedtest.AssertInside(t, prompt(), "ユーザーの回答", promptIONeedle)
	})
	t.Run("読めない応答の本文をエラーに含めない", func(t *testing.T) {
		client, _ := newPromptCaptureServer(t, "JSON ではない応答 "+promptIONeedle)
		v := NewJobCategoryValidator(client, &jobCategoryRepoMock{})

		_, err := v.ValidateJobCategory(guardedCtx(), "営業です "+promptIONeedle)

		if err == nil {
			t.Fatal("読めない応答がエラーにならない")
		}
		if strings.Contains(err.Error(), promptIONeedle) {
			t.Fatalf("応答の本文がエラーに含まれる: %v", err)
		}
	})
}

// 回答の評価と回答の判定: 応答を読めなかったとき、ログに応答の本文を出さない（長さだけ）。
func TestParseFailureLogsDoNotContainResponse(t *testing.T) {
	t.Run("回答の判定", func(t *testing.T) {
		logs := captureLog(t)

		if parseAnswerValidity("JSON ではない応答 " + promptIONeedle) {
			t.Fatal("読めない応答を有効にした")
		}
		assertLogHidesNeedle(t, logs.String())
	})
	t.Run("回答の評価", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			// JSON としては読めるが、スコアが数値でないので評価の形には読めない
			content, _ := json.Marshal(map[string]any{"score": promptIONeedle})
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": string(content)}}},
			})
		}))
		t.Cleanup(srv.Close)
		e := NewAnswerEvaluatorWithLLM(internalOpenAI.NewWithBaseURL(srv.URL, "gpt-4o-mini"))
		logs := captureLog(t)

		if got, _ := e.llmEvaluateWithPromptVersion(guardedCtx(), "質問", "回答です"); got != nil {
			t.Fatalf("読めない応答で評価が返った: %+v", got)
		}
		assertLogHidesNeedle(t, logs.String())
	})
}

func assertLogHidesNeedle(t *testing.T, logs string) {
	t.Helper()
	if !strings.Contains(logs, "chars=") {
		t.Fatalf("読めなかったことと長さがログに出ない:\n%s", logs)
	}
	if strings.Contains(logs, promptIONeedle) {
		t.Fatalf("応答の本文がログに出ている:\n%s", logs)
	}
}

// 空の回答は区切りが付かないので、回答が無いことをはっきり書く。
func TestAnswerForPrompt(t *testing.T) {
	if got := answerForPrompt("  "); got != "（回答なし）" {
		t.Fatalf("空の回答 = %q", got)
	}
	untrustedtest.AssertInside(t, answerForPrompt("営業 "+promptIONeedle), "ユーザーの回答", promptIONeedle)
}

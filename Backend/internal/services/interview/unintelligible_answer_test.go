package interview

import (
	"Backend/internal/models"
	"Backend/internal/services/flywheel"
	"context"
	"errors"
	"strings"
	"testing"
)

// TestIsUnintelligibleAnswer は SOCAIAGENT-1063 の定型句判定を固定する。
func TestIsUnintelligibleAnswer(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		text string
		want bool
	}{
		{"全角括弧の定型句", "（聞き取れませんでした）", true},
		{"半角括弧の定型句", "(聞き取れませんでした)", true},
		{"括弧なしの定型句", "聞き取れませんでした", true},
		{"前後に空白がある定型句", "  （聞き取れませんでした）\n", true},
		{"空文字", "", true},
		{"空白のみ", " \t\n　", true},
		{"通常の回答", "学園祭の実行委員として予算を管理しました", false},
		{"定型句を含む長文", "電話で聞き取れませんでしたと言われた経験から、確認を徹底しています", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := IsUnintelligibleAnswer(tt.text); got != tt.want {
				t.Fatalf("IsUnintelligibleAnswer(%q)=%v want %v", tt.text, got, tt.want)
			}
		})
	}
}

// TestFilterScorableUtterances は定型句の回答だけを採点入力から外すことを確かめる。
// 面接官の発話は文脈として残す。
func TestFilterScorableUtterances(t *testing.T) {
	t.Parallel()
	utterances := []models.InterviewUtterance{
		{ID: 1, Role: "ai", Text: "自己紹介をお願いします"},
		{ID: 2, Role: "user", Text: "情報工学科の学生です"},
		{ID: 3, Role: "ai", Text: "学生時代に力を入れたことは？"},
		{ID: 4, Role: "user", Text: UnintelligibleAnswerText},
		{ID: 5, Role: "ai", Text: "すみません、もう一度お願いします"},
		{ID: 6, Role: "user", Text: "サークルの会計を担当しました"},
		{ID: 7, Role: "user", Text: "予算を2割削減しました"},
	}

	got := filterScorableUtterances(utterances)

	transcript := BuildTranscript(got)
	if strings.Contains(transcript, "聞き取れませんでした") {
		t.Fatalf("LLM へ渡す書き起こしに定型句が残っている: %q", transcript)
	}
	if !strings.Contains(transcript, "自己紹介をお願いします") {
		t.Fatalf("面接官の発話まで消えている: %q", transcript)
	}
	if stats := flywheel.NewInterviewTranscriptStats(got); stats.UserTurns != 3 {
		t.Fatalf("UserTurns=%d want 3", stats.UserTurns)
	}
	if len(utterances) != 7 || utterances[3].Text != UnintelligibleAnswerText {
		t.Fatal("元の発話（保存・表示用）が書き換えられている")
	}
}

// TestGenerateReport_NoValidAnswers は、有効な回答が0件なら
// LLM 採点・シャドー採点・スコア反映へ進まずに ErrNoUtterances 系で止まることを確かめる。
// openaiClient が nil なので、LLM まで進めば panic かエラーになる。
func TestGenerateReport_NoValidAnswers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		utterances []models.InterviewUtterance
	}{
		{
			name: "回答がすべて定型句",
			utterances: []models.InterviewUtterance{
				{ID: 1, Role: "ai", Text: "自己紹介をお願いします"},
				{ID: 2, Role: "user", Text: UnintelligibleAnswerText},
				{ID: 3, Role: "ai", Text: "もう一度お願いします"},
				{ID: 4, Role: "user", Text: "(聞き取れませんでした)"},
			},
		},
		{
			name: "面接官の発話しか無い",
			utterances: []models.InterviewUtterance{
				{ID: 1, Role: "ai", Text: "学生時代に力を入れたことを教えてください。"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			sessionRepo := newSessionRepoStub(&models.InterviewSession{ID: 7, UserID: 3, Status: "finished"})
			reportRepo := &reportRepoStub{}
			svc := NewInterviewService(sessionRepo, &utterRepoStub{utterances: tt.utterances}, reportRepo, nil, nil, nil, nil)

			err := svc.GenerateReportForSession(context.Background(), 7)

			if !errors.Is(err, ErrNoUtterances) || !errors.Is(err, ErrNoValidAnswers) {
				t.Fatalf("err=%v want ErrNoValidAnswers（ErrNoUtterances をラップ）", err)
			}
			if reportRepo.upsertCalls != 0 || reportRepo.claimCalls != 0 {
				t.Fatalf("Upsert=%d Claim=%d: レポート保存・スコア反映に進んでいる", reportRepo.upsertCalls, reportRepo.claimCalls)
			}
		})
	}
}

package chat

import (
	"strings"
	"testing"

	"Backend/domain/repository"
	"Backend/internal/models"
)

// 本番の経路（ProcessChat）で、職種決定 → 希望の質問 → 最後の希望への答え → 診断の1問目 を流す（SOCAIAGENT-850）。
// データはすべて合成。

type scenarioValidationRepo struct {
	repository.SessionValidationRepository
}

func (scenarioValidationRepo) IsTerminated(string) (bool, error) { return false, nil }

// scenarioMsgRepo は保存した会話をそのまま履歴として返す。
type scenarioMsgRepo struct {
	repository.ChatMessageRepository
	msgs []models.ChatMessage
}

func (r *scenarioMsgRepo) Create(m *models.ChatMessage) error {
	r.msgs = append(r.msgs, *m)
	return nil
}

func (r *scenarioMsgRepo) FindRecentBySessionIDForUser(string, uint, int) ([]models.ChatMessage, error) {
	return append([]models.ChatMessage(nil), r.msgs...), nil
}

// scenarioPhaseRepo は job_analysis を持たない（職種決定で進捗を書き換えないので、進捗の更新は診断の回答だけになる）。
type scenarioPhaseRepo struct{ charPhaseRepo }

func (scenarioPhaseRepo) FindByName(string) (*models.AnalysisPhase, error) { return nil, nil }

type countingGrowth struct{ n int }

func (g *countingGrowth) Record(uint, string, string) { g.n++ }

func TestProcessChat_PreferenceThenFirstDiagnosisQuestion(t *testing.T) {
	t.Setenv("MATCHING_PREFERENCE_TIER", "")
	ai, client := newScriptedAIServer(t, "チームで取り組んだことを教えてください。")
	phases := []models.AnalysisPhase{*charPhase(1, "job_analysis", 3, 5), *charPhase(2, "interest_analysis", 3, 0)}
	progressRepo := &charProgressRepo{progresses: []models.UserAnalysisProgress{{ID: 10, PhaseID: 1, ValidAnswers: 5, IsCompleted: true}, {ID: 11, PhaseID: 2, Phase: charPhase(2, "interest_analysis", 3, 0)}}}
	msgs := &scenarioMsgRepo{msgs: []models.ChatMessage{{Role: "assistant", Content: "初めまして！あなたの適性診断をサポートします。\n\nまず、どの職種に興味がありますか？以下から選んでください：\n\n1. エンジニア（プログラミング、開発）\n2. 営業（顧客対応、提案）\n\n番号で答えても、職種名で答えても構いません。"}}}
	growthRec := &countingGrowth{}
	store := newMemPrefStore()
	s := &ChatService{
		aiClient:                client,
		chatMessageRepo:         msgs,
		sessionValidationRepo:   scenarioValidationRepo{},
		conversationContextRepo: &prefCtxRepo{},
		jobCategoryRepo:         prefJobRepo{},
		jobValidator:            &JobCategoryValidator{jobCategoryRepo: prefJobRepo{}},
		aiGeneratedQuestionRepo: &charAIQuestionRepo{},
		userWeightScoreRepo:     &charScoreRepo{},
		predefinedQuestionRepo:  &stubPredefinedRepo{},
		// 中途: 新卒向けの言い換え（AI 呼び出し）を挟まず、AI は質問の生成だけにする
		userRepo:     &charUserRepo{user: &models.User{TargetLevel: "中途"}},
		phaseRepo:    &scenarioPhaseRepo{charPhaseRepo{phases: phases}},
		progressRepo: progressRepo,
	}
	s.SetPreferenceStore(store)
	s.SetGrowthRecorder(growthRec)

	freeText := "バックエンドの仕事がしたいです。東京で働きたいです。"
	turns := []struct {
		req     ChatRequest
		wantHas string
	}{
		{ChatRequest{Message: freeText, ConsultIntent: ConsultIntentFree}, "職種: Webエンジニア"},
		{ChatRequest{Message: "1", JobCategoryID: 3}, leadIndustry},
		{ChatRequest{Message: "1", JobCategoryID: 3}, "それでは、適性診断を始めますね"},
	}
	var last *ChatResponse
	for i, tt := range turns {
		tt.req.UserID, tt.req.SessionID = 42, "s1"
		resp, err := s.ProcessChat(guardedCtx(), tt.req)
		if err != nil {
			t.Fatalf("turn %d: %v", i, err)
		}
		if !strings.Contains(resp.Response, tt.wantHas) {
			t.Fatalf("turn %d: %q を含むはず: %q", i, tt.wantHas, resp.Response)
		}
		last = resp
	}

	if !strings.Contains(last.Response, "チームで取り組んだことを教えてください。") {
		t.Fatalf("診断の1問目: %q", last.Response)
	}
	if growthRec.n != 1 {
		t.Fatalf("成長の記録は職種を決めた1回だけ: %d", growthRec.n)
	}
	// 希望への答えは採点しない（採点は AI を呼ぶ）。AI は質問の生成の1回だけ
	if len(ai.prompts) != 1 {
		t.Fatalf("AI 呼び出し = %d want 1（希望への答えを採点した？）", len(ai.prompts))
	}
	if len(progressRepo.updated) != 0 {
		t.Fatalf("希望への答えで valid_answers を増やさない: %+v", progressRepo.updated)
	}
	if got := store.rows["s1"]; got == nil || got.Asking != "" || got.Industries != "IT・ソフトウェア" || got.Prefectures != "東京都" {
		t.Fatalf("希望: %+v", got)
	}
	prompt := ai.prompts[0]
	for _, leak := range []string{leadConfirm, leadIndustry, "合っていますか"} {
		if strings.Contains(prompt, leak) {
			t.Fatalf("質問生成の LLM 入力に希望の質問 %q が入っている:\n%s", leak, prompt)
		}
	}
	if strings.Contains(prompt, "user: 1") {
		t.Fatalf("質問生成の LLM 入力に希望への答えが入っている:\n%s", prompt)
	}
	if !strings.Contains(prompt, freeText) {
		t.Fatalf("相談の最初の自由入力は残す:\n%s", prompt)
	}
}

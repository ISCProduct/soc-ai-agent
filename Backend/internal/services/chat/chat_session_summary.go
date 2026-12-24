package chat

import (
	"Backend/internal/aimodel"
	"Backend/internal/services/shared"
	"Backend/internal/usagectx"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
)

// sessionSummaryForResponse は要約を応答へ載せる。生成に失敗しても診断完了の応答は止めない。
// 要約そのものが応答本文に入るため、ここでは非同期にしない。
func (s *ChatService) sessionSummaryForResponse(ctx context.Context, userID uint, sessionID string) *SessionSummary {
	summary, err := s.buildAndSaveSessionSummary(ctx, userID, sessionID)
	if err != nil {
		log.Printf("Warning: failed to build session summary: user=%d session=%s err=%v\n", userID, sessionID, err)
	}
	return summary
}

// summaryWindow は要約に使う直近の発言の件数。
const summaryWindow = 30

// buildAndSaveSessionSummary チャットセッションの要約（強み・注意点・おすすめの働き方）を生成し、DBに保存します。
func (s *ChatService) buildAndSaveSessionSummary(ctx context.Context, userID uint, sessionID string) (*SessionSummary, error) {
	if s.aiClient == nil || s.chatMessageRepo == nil || s.userWeightScoreRepo == nil || s.conversationContextRepo == nil {
		return nil, fmt.Errorf("dependencies missing for summary generation")
	}

	// 直近のユーザーメッセージを収集
	// 1件多く読む: 窓の先頭が希望への答えでも、直前の質問を見て除ける
	msgs, err := s.chatMessageRepo.FindRecentBySessionIDForUser(sessionID, userID, summaryWindow+1)
	if err != nil {
		return nil, err
	}
	// 希望（分野・勤務地）への答えは診断の材料ではないので入れない（SOCAIAGENT-850）
	userContext := strings.Join(shared.DiagnosisUserTexts(msgs, summaryWindow), "\n---\n")

	// スコア要約
	// 点数順の上位3カテゴリ。読めないときは誤った要約を作らない（SOCAIAGENT-1073）
	scores, err := s.userWeightScoreRepo.FindTopCategories(userID, sessionID, 3)
	if err != nil {
		return nil, fmt.Errorf("load top categories: %w", err)
	}
	topCats := ""
	for i, sc := range scores {
		if i > 0 {
			topCats += "\n"
		}
		topCats += fmt.Sprintf("- %s: %.0f", sc.WeightCategory, sc.Score)
	}

	contextBytes, _ := json.Marshal(map[string]any{
		"top_scores": topCats,
	})

	systemPrompt := "あなたは就職適性診断の専門家です。以下の情報をもとに、ユーザー向けに短く親しみやすい日本語で要約を生成してください。出力は必ずJSONのみを返してください。フォーマット: {\"strengths\": \"...\", \"weaknesses\": \"...\", \"recommended_working_style\": \"...\"}。各項目は2〜3文、合計で200文字程度を目安にしてください。"
	userPrompt := "解析情報: " + string(contextBytes) + "\n\n直近のユーザーメッセージ:\n" + userContext

	ctx = usagectx.WithFeature(ctx, usagectx.FeatureChatSummary)
	raw, err := s.aiClient.ChatCompletionJSON(ctx, systemPrompt, userPrompt, 0.2, 400, aimodel.For(aimodel.StageChatSummary))
	if err != nil {
		log.Printf("LLM session summary generation failed: %v", err)
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("empty summary from LLM")
	}

	var parsed SessionSummary
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		// JSONパースに失敗した場合は生テキストとして保存して終了
		_ = s.conversationContextRepo.SetSessionSummary(userID, sessionID, raw)
		return nil, fmt.Errorf("failed to parse summary json: %w", err)
	}

	// 永続化（生JSONを保存）
	if err := s.conversationContextRepo.SetSessionSummary(userID, sessionID, raw); err != nil {
		log.Printf("failed to persist session summary: %v", err)
	}

	return &parsed, nil
}

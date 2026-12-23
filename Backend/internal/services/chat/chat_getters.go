package chat

import (
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/usagectx"
	"context"
	"errors"
	"log"
	"strings"
	"time"
)

// GetChatHistoryForUser は指定ユーザーのメッセージだけを返す（#1156）。
// 所有者以外には1件も返らないため、呼び出し側の所有者比較に依存しない。
func (s *ChatService) GetChatHistoryForUser(sessionID string, userID uint) ([]models.ChatMessage, error) {
	return s.chatMessageRepo.FindBySessionIDForUser(sessionID, userID)
}

// SessionHasOtherUserMessages は session_id に自分以外のメッセージがあるかを返す（#1156）。
// あれば所有者判定を拒否する（混在セッションはフェイルクローズ）。
func (s *ChatService) SessionHasOtherUserMessages(sessionID string, userID uint) (bool, error) {
	return s.chatMessageRepo.ExistsBySessionIDForOtherUser(sessionID, userID)
}

// ClaimSessionOwnership は session_id の新規開始を、DB レベルで最初の所有者だけが獲得できるようにする。
func (s *ChatService) ClaimSessionOwnership(sessionID string, userID uint) error {
	return s.sessionValidationRepo.ClaimSessionOwnership(sessionID, userID)
}

// GetUserScores ユーザーのスコアを取得
func (s *ChatService) GetUserScores(userID uint, sessionID string) ([]models.UserWeightScore, error) {
	return s.userWeightScoreRepo.FindByUserAndSession(userID, sessionID)
}

// GetTopRecommendations トップNの適性カテゴリを取得
func (s *ChatService) GetTopRecommendations(userID uint, sessionID string, limit int) ([]models.UserWeightScore, error) {
	return s.userWeightScoreRepo.FindTopCategories(userID, sessionID, limit)
}

// GetUserChatSessions ユーザーのチャットセッション一覧を取得
func (s *ChatService) GetUserChatSessions(userID uint) ([]models.ChatSession, error) {
	return s.chatMessageRepo.GetUserSessions(userID)
}

// questionAICall は質問の生成・言い換え用の AI 呼び出し（機能名 chat_question）。
// 呼び出し元が別の機能名を付けていれば、そちらを残す（#1993）。
func (s *ChatService) questionAICall(ctx context.Context, prompt string) (string, error) {
	return s.aiCallWithRetries(usagectx.WithDefaultFeature(ctx, usagectx.FeatureChatQuestion), prompt)
}

// aiCallWithRetries AI呼び出しをリトライして安定化させる（最大3回）
//
// 機能名は呼び出し元で付ける（質問の生成・言い換えは questionAICall、職種の採点は chat_answer_eval）。
// ここで既定を付けると、付け忘れた新しい用途が unknown にならずに別の機能へ計上され、
// 「unknown の件数＝未計測の経路」という指標が効かなくなる（#1993）。
func (s *ChatService) aiCallWithRetries(ctx context.Context, prompt string) (string, error) {
	var resp string
	var err error
	backoffs := []time.Duration{500 * time.Millisecond, 1 * time.Second, 2 * time.Second}
	for i := 0; i < len(backoffs); i++ {
		resp, err = s.aiClient.Responses(ctx, prompt) // ai-usage: feature set by questionAICall / chat_job_helpers（#1993。ここでは既定を付けない）
		if err == nil && strings.TrimSpace(resp) != "" {
			return resp, nil
		}
		if err == nil {
			err = errors.New("empty response")
		}
		// 伏字を準備できなかったときは、何度やっても同じ結果なので再試行しない（外部へは何も送っていない）
		if errors.Is(err, openai.ErrInputGuardFailed) {
			return "", err
		}
		// log and wait before retry
		log.Printf("Warning: AI call failed or empty response (attempt %d): %v\n", i+1, err)
		if i == len(backoffs)-1 {
			break
		}
		select {
		case <-time.After(backoffs[i]):
			// continue
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	// last attempt with final call (no extra wait)
	resp, err = s.aiClient.Responses(ctx, prompt) // ai-usage: feature set by questionAICall / chat_job_helpers（#1993。ここでは既定を付けない）
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(resp) == "" {
		return "", errors.New("empty response")
	}
	return resp, nil
}

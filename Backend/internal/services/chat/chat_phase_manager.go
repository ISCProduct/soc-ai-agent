package chat

import (
	"Backend/internal/models"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// getCurrentOrNextPhase 現在のフェーズを取得または次のフェーズを開始
func (s *ChatService) getCurrentOrNextPhase(ctx context.Context, userID uint, sessionID string) (*models.UserAnalysisProgress, error) {
	allPhases, err := s.phaseRepo.FindAll()
	if err != nil {
		return nil, err
	}

	progresses, err := s.progressRepo.FindByUserAndSession(userID, sessionID)
	if err != nil {
		return nil, err
	}
	progressMap := make(map[uint]*models.UserAnalysisProgress, len(progresses))
	for i := range progresses {
		progressMap[progresses[i].PhaseID] = &progresses[i]
	}

	// 次の未完了フェーズを見つける
	for _, phase := range allPhases {
		if progress, exists := progressMap[phase.ID]; exists {
			if progress.Phase == nil {
				phaseCopy := phase
				progress.Phase = &phaseCopy
			}
			if isPhaseComplete(progress.ValidAnswers, progress.Phase) {
				continue
			}
			return progress, nil
		}
		return s.progressRepo.FindOrCreate(userID, sessionID, phase.ID)
	}

	// 全フェーズ完了
	return nil, fmt.Errorf("all phases completed")
}

// updatePhaseProgress フェーズの進捗を更新
func (s *ChatService) updatePhaseProgress(progress *models.UserAnalysisProgress, isValidAnswer bool) error {
	progress.QuestionsAsked++
	if isValidAnswer {
		progress.ValidAnswers++
	} else {
		progress.InvalidAnswers++
	}

	progress.CompletionScore = phaseCompletionScore(progress.ValidAnswers, progress.Phase)
	newIsCompleted := isPhaseComplete(progress.ValidAnswers, progress.Phase)
	if newIsCompleted {
		if !progress.IsCompleted {
			now := time.Now()
			progress.CompletedAt = &now
			phaseLabel := "分析"
			if progress.Phase != nil {
				if progress.Phase.DisplayName != "" {
					phaseLabel = progress.Phase.DisplayName
				} else if progress.Phase.PhaseName != "" {
					phaseLabel = progress.Phase.PhaseName
				}
			}
			slog.Info("分析フェーズが完了しました", "phase", phaseLabel)
		}
	} else {
		progress.CompletedAt = nil
	}
	progress.IsCompleted = newIsCompleted

	return s.progressRepo.Update(progress)
}

// buildPhaseProgressResponse フェーズ進捗レスポンスを構築
func (s *ChatService) buildPhaseProgressResponse(userID uint, sessionID string) ([]PhaseProgress, *PhaseProgress, error) {
	progresses, err := s.progressRepo.FindByUserAndSession(userID, sessionID)
	if err != nil {
		return nil, nil, err
	}
	allPhases, err := s.phaseRepo.FindAll()
	if err != nil {
		return nil, nil, err
	}

	progressMap := make(map[uint]*models.UserAnalysisProgress)
	for i := range progresses {
		progressMap[progresses[i].PhaseID] = &progresses[i]
	}

	var result []PhaseProgress
	var current *PhaseProgress

	for _, phase := range allPhases {
		pp := PhaseProgress{
			PhaseID:      phase.ID,
			PhaseName:    phase.PhaseName,
			DisplayName:  phase.DisplayName,
			MinQuestions: phase.MinQuestions,
			MaxQuestions: phase.MaxQuestions,
		}

		if progress, exists := progressMap[phase.ID]; exists {
			completionScore := phaseCompletionScore(progress.ValidAnswers, &phase)
			pp.QuestionsAsked = progress.QuestionsAsked
			pp.ValidAnswers = progress.ValidAnswers
			pp.CompletionScore = completionScore
			pp.IsCompleted = isPhaseComplete(progress.ValidAnswers, &phase)

			if !pp.IsCompleted && current == nil {
				current = &pp
			}
		}

		result = append(result, pp)
	}

	return result, current, nil
}

func phaseCompletionScore(validAnswers int, phase *models.AnalysisPhase) float64 {
	if phase == nil {
		return 0
	}
	required := phase.MaxQuestions
	if required <= 0 {
		required = phase.MinQuestions
	}
	if required <= 0 {
		return 0
	}
	score := (float64(validAnswers) / float64(required)) * 100
	if score > 100 {
		return 100
	}
	if score < 0 {
		return 0
	}
	return score
}

func isPhaseComplete(validAnswers int, phase *models.AnalysisPhase) bool {
	if phase == nil {
		return false
	}
	required := phase.MaxQuestions
	if required <= 0 {
		required = phase.MinQuestions
	}
	if required <= 0 {
		return false
	}
	return validAnswers >= required
}

func (s *ChatService) getLastPhaseProgress(userID uint, sessionID string) (*models.UserAnalysisProgress, error) {
	progresses, err := s.progressRepo.FindByUserAndSession(userID, sessionID)
	if err != nil {
		return nil, err
	}
	if len(progresses) == 0 {
		return nil, fmt.Errorf("no phase progress found")
	}
	return &progresses[len(progresses)-1], nil
}

func shouldForceTextQuestion(history []models.ChatMessage, currentPhase *models.UserAnalysisProgress) bool {
	if currentPhase == nil || currentPhase.Phase == nil {
		return false
	}
	minText := minTextQuestionsForPhase(currentPhase.Phase.PhaseName)
	if minText == 0 {
		return false
	}
	if currentPhase.QuestionsAsked == 0 {
		return true
	}
	textCount := countTextQuestionsInPhase(history, currentPhase.QuestionsAsked)
	return textCount < minText
}

func minTextQuestionsForPhase(phaseName string) int {
	switch phaseName {
	case "job_analysis", "interest_analysis", "aptitude_analysis", "future_analysis":
		return 1
	default:
		return 0
	}
}

func countTextQuestionsInPhase(history []models.ChatMessage, phaseQuestionsAsked int) int {
	if phaseQuestionsAsked <= 0 {
		return 0
	}
	textCount := 0
	questionCount := 0
	for i := len(history) - 1; i >= 0; i-- {
		msg := history[i]
		if msg.Role != "assistant" {
			continue
		}
		questionText := normalizeQuestionText(msg.Content)
		if questionText == "" || !isQuestion(questionText) {
			continue
		}
		questionCount++
		if isTextBasedQuestion(questionText) {
			textCount++
		}
		if questionCount >= phaseQuestionsAsked {
			break
		}
	}
	return textCount
}

func countUserAnswers(history []models.ChatMessage) int {
	count := 0
	for _, msg := range DiagnosisMessages(history) {
		if msg.Role == "user" {
			count++
		}
	}
	return count
}

// DiagnosisMessages は、会話から希望（分野・勤務地）の質問とその答えを除いたもの（SOCAIAGENT-850）。
// 希望への答えは診断の回答ではないので、回答数・品質チェック・要約・質問生成の材料にしない。
// 答えは「直前の assistant が希望の質問か」で見分ける（相談の最初の自由入力や職種の答えは残る）。
func DiagnosisMessages(history []models.ChatMessage) []models.ChatMessage {
	out := make([]models.ChatMessage, 0, len(history))
	lastAssistant := ""
	for _, msg := range history {
		switch msg.Role {
		case "assistant":
			lastAssistant = msg.Content
			if isPreferenceQuestion(msg.Content) {
				continue
			}
		case "user":
			if isPreferenceQuestion(lastAssistant) {
				continue
			}
		}
		out = append(out, msg)
	}
	return out
}

// DiagnosisUserTexts は、要約の LLM に渡す本人の発言（希望への答えと空の発言を除く）。
func DiagnosisUserTexts(history []models.ChatMessage) []string {
	var texts []string
	for _, m := range DiagnosisMessages(history) {
		if m.Role == "user" && strings.TrimSpace(m.Content) != "" {
			texts = append(texts, m.Content)
		}
	}
	return texts
}

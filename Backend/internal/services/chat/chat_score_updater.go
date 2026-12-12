package chat

import (
	"Backend/domain/repository"
	"Backend/domain/valueobject"
	"Backend/internal/logsafe"
	"Backend/internal/models"
	"Backend/internal/services/shared"
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
)

// scoreAnswer は回答を選択肢と文章に振り分けて採点し、スコアを更新する。
// 戻り値の bool は「有効な品質回答かどうか」を示す（進捗カウントに使用）。
func (s *ChatService) scoreAnswer(ctx context.Context, userID uint, sessionID, answer string, jobCategoryID uint, history []models.ChatMessage) bool {
	trimmedAnswer := strings.TrimSpace(answer)
	lastAssistantQuestion := findLastAssistantQuestion(history)
	resolved := ResolveChoiceAnswer(lastAssistantQuestion, trimmedAnswer)
	log.Printf("[ProcessChat] Checking answer: chars=%d resolved_choice=%v letter=%q reason_chars=%d free_text=%v\n",
		logsafe.Chars(trimmedAnswer), resolved.IsChoice, resolved.Letter, logsafe.Chars(resolved.Reason), resolved.IsFreeText)
	isQualityAnswer := false
	if resolved.IsChoice && s.isChoiceAnswer(resolved.Letter) {
		log.Printf("[ProcessChat] Processing as choice answer\n")
		var err error
		isQualityAnswer, err = s.processChoiceAnswer(ctx, userID, sessionID, resolved.Letter, resolved.Reason, history, jobCategoryID)
		if err != nil {
			log.Printf("Warning: failed to process choice answer: %v\n", err)
		}
	} else {
		log.Printf("[ProcessChat] Processing as text answer\n")
		var err error
		isQualityAnswer, err = s.analyzeAndUpdateWeights(ctx, userID, sessionID, resolved.Text, jobCategoryID, history)
		if err != nil {
			log.Printf("Warning: failed to update weights: %v\n", err)
		}
	}
	return isQualityAnswer
}

// analyzeAndUpdateWeights ユーザーの回答を分析し重み係数を更新する。
// 戻り値の bool は「有効な品質回答かどうか」を示す（進捗カウントに使用）。
//
// history は呼び出し元が取得済みのものを受け取る。
// 以前はここで直近5件を取り直していたが、案内や警告が往復すると元の質問が
// 窓から外れ、軸を失って別の軸へ採点していた。回答の検証・選択肢の解決は
// 呼び出し元の履歴を見ているので、採点も同じものを見る。
func (s *ChatService) analyzeAndUpdateWeights(ctx context.Context, userID uint, sessionID, message string, jobCategoryID uint, history []models.ChatMessage) (bool, error) {
	// 出題時に保存した軸。推測より確実なので、あればこれを使う(#1333)。
	lastQuestion, storedCategory := lastQuestionForScoring(history)

	if strings.TrimSpace(lastQuestion) == "" {
		log.Printf("Warning: no previous question found for scoring\n")
		// 質問が見つからない場合は進捗を進める（チャット開始直後など）
		return true, nil
	}
	// 保存された軸があるなら診断の出題。職種選択の判定より保存値を優先する。
	// （判定は本文のキーワードなので、選択肢に「役割」「興味」などが入ると倒れる）
	if storedCategory == "" && s.isJobSelectionQuestion(lastQuestion) {
		log.Printf("Skipping analysis for job selection question\n")
		return true, nil
	}

	// 出題時に狙った軸を最優先する。質問文からの推測は、キーワードに
	// 当たらない質問が既定の技術志向に落ちるため、狙った軸が未評価のまま
	// 残って次のターンでも同じ軸が選ばれる。15問で6軸しか埋まらない原因(#1333)。
	// 保存が無い過去のメッセージのみ、従来どおり推測にフォールバックする。
	targetCategory := storedCategory
	if targetCategory == "" {
		targetCategory = s.inferCategoryFromQuestion(lastQuestion)
	}
	scoreAnswer := message
	isChoice := false
	if !isTextBasedQuestion(lastQuestion) {
		resolved := ResolveChoiceAnswer(lastQuestion, message)
		if resolved.IsChoice {
			isChoice = true
			scoreAnswer = resolved.Letter
		}
		// マッチしない自由記述（その他）は isChoice=false で文章採点する
	}

	result := s.answerEvaluator.EvaluateHumanScoringWithContext(ctx, lastQuestion, scoreAnswer, isChoice, jobCategoryID != 0, nil)
	if result.Action == PrecheckSkip {
		// 「わかりません」などのスキップフレーズは進捗カウントしない
		log.Printf("Skipping progress: skip phrase detected (%s)\n", result.Reason)
		return false, nil
	}
	if result.Action == PrecheckIgnore {
		// 空・極短回答も進捗カウントしない
		log.Printf("Skipping progress: answer ignored (%s)\n", result.Reason)
		return false, nil
	}
	result = floorEngagedShortScore(scoreAnswer, result)
	if result.Score <= 0 {
		log.Printf("No human score applied (score=%d), not counting for progress\n", result.Score)
		return false, nil
	}

	if err := s.updateCategoryScore(userID, sessionID, targetCategory, result.Score, result.PromptVersion); err != nil {
		return false, err
	}
	return true, nil
}

// processChoiceAnswer 選択肢回答を処理してスコアを更新する。
// reason の有無・矛盾で軸スコアを中立寄りに減衰する（文章品質スコアとは混ぜない）。
// 戻り値の bool は「有効な品質回答かどうか」を示す（進捗カウントに使用）。
func (s *ChatService) processChoiceAnswer(ctx context.Context, userID uint, sessionID, answer, reason string, history []models.ChatMessage, jobCategoryID uint) (bool, error) {
	// 最後のAIの質問を取得。出題時に保存した軸があればそれを正とする(#1333)。
	lastQuestion, targetCategory := lastQuestionForScoring(history)

	if lastQuestion == "" {
		return false, fmt.Errorf("no previous question found")
	}
	// 出題時に軸を保存してあるなら、それは採点対象の質問。
	// 本文のキーワード判定は「選んでください」＋「興味」のような語の同居でも
	// 職種選択に倒れるので、保存値があるときはそちらを信じる(#1333)。
	// 職種選択の質問は軸を持たずに保存される。
	if targetCategory == "" && s.isJobSelectionQuestion(lastQuestion) {
		log.Printf("[Choice Answer] Skipping score update for job selection question\n")
		// 職種選択は進捗カウントする（ユーザーが意思表示した）
		return true, nil
	}

	// AIが生成した質問から対象カテゴリを特定
	aiQuestions, err := s.aiGeneratedQuestionRepo.FindByUserAndSession(userID, sessionID)
	if err != nil {
		return false, fmt.Errorf("failed to get AI questions: %w", err)
	}

	// 保存済みの軸があるならそれが最も確実なので、テンプレート由来の上書きはしない。
	if targetCategory == "" {
		for i := len(aiQuestions) - 1; i >= 0; i-- {
			if strings.Contains(lastQuestion, aiQuestions[i].QuestionText) ||
				strings.Contains(aiQuestions[i].QuestionText, strings.Split(lastQuestion, "\n")[0]) {
				if aiQuestions[i].Template != nil {
					targetCategory = aiQuestions[i].Template.Category
				}
				break
			}
		}
	}

	if targetCategory == "" {
		targetCategory = s.inferCategoryFromQuestion(lastQuestion)
	}

	log.Printf("[Choice Answer] Processing choice '%s' reason_chars=%d for category: %s\n", answer, logsafe.Chars(reason), targetCategory) // logpolicy:ok answer は選択肢の記号（A〜E）で、学生の自由記述ではない（reason は文字数だけを出す）

	result := s.answerEvaluator.EvaluateHumanScoring(lastQuestion, answer, true, jobCategoryID != 0, nil)
	if result.Action != PrecheckScore {
		log.Printf("Skipping choice scoring due to precheck: %s\n", result.Reason)
		return false, nil
	}

	finalScore, evidenceFlags := AdjustChoiceAxisScore(result.Score, reason)
	log.Printf("[Choice Answer] axis score choice=%d -> adjusted=%d flags=%v reason_len=%d\n",
		result.Score, finalScore, evidenceFlags, len([]rune(strings.TrimSpace(reason))))

	if err := s.updateCategoryScore(userID, sessionID, targetCategory, finalScore, ""); err != nil {
		return false, err
	}
	// 選択肢回答は選択した内容に関わらず有効（スコア0でも意思表示）
	return true, nil
}

// inferCategoryFromQuestion 質問文からカテゴリを推測
func (s *ChatService) inferCategoryFromQuestion(question string) string {
	// 実際に出題される質問文の語彙まで含める。
	// ここに載っていない語しか持たない質問は default(技術志向) に落ち、
	// 出題したカテゴリが永久に未評価のままループするため（#929）。
	// question_category_roundtrip_test.go がこの整合を強制する。
	//
	// 走査は valueobject.AllWeightCategories() の順で行うので、
	// 複数カテゴリに当たる語は「正典の並びで先に来た方」が勝つ。
	// 曖昧な語を足すときは、先行カテゴリを奪わないか確認すること。
	categoryKeywords := map[string][]string{
		"技術志向":       {"技術", "プログラミング", "コーディング", "アルゴリズム", "システム設計", "技術的"},
		"チームワーク志向":   {"協力", "協働", "連携", "メンバー", "共同", "チームで", "チームの"},
		"リーダーシップ志向":  {"リーダー", "指導", "率いる", "マネジメント", "方向性", "意思決定", "まとめた", "まとめ役", "主導", "リード", "巻き込"},
		"創造性志向":      {"創造", "アイデア", "発想", "革新", "イノベーション", "工夫", "改善"},
		"安定志向":       {"安定", "確実", "堅実", "リスク回避", "慎重", "腰を据え", "落ち着いた環境", "長く"},
		"成長志向":       {"成長", "キャリア", "昇進", "スキルアップ", "学習", "学ぶ", "学んだ", "新しく始め"},
		"ワークライフバランス": {"ワークライフ", "残業", "休日", "プライベート", "働き方", "時間の使い方", "時間配分"},
		"チャレンジ志向":    {"チャレンジ", "挑戦", "困難", "新しいこと", "未経験", "乗り越え", "プレッシャー", "切り替え"},
		"細部志向":       {"細部", "詳細", "正確", "精密", "丁寧", "計画", "期限"},
		"コミュニケーション力": {"コミュニケーション", "説明", "伝え", "対話", "話す", "プレゼン", "発表", "調整", "やり取り"},
	}

	questionLower := strings.ToLower(question)
	// map をそのまま range すると反復順がランダムになり、複数カテゴリの
	// キーワードに当たる質問で「同じ質問・同じ回答でもリクエストごとに
	// 採点先が変わる」という非決定性が生まれる。正典の並び順で走査して固定する（#929）。
	for _, c := range valueobject.AllWeightCategories() {
		for _, keyword := range categoryKeywords[string(c)] {
			if strings.Contains(questionLower, strings.ToLower(keyword)) {
				return string(c)
			}
		}
	}

	return string(valueobject.CategoryTechnical) // デフォルト
}

// updateCategoryScore カテゴリスコアを更新
func (s *ChatService) updateCategoryScore(userID uint, sessionID, category string, score int, promptVersion string) error {
	// 既存のスコアを取得
	existingScore, err := s.userWeightScoreRepo.FindByUserSessionAndCategory(userID, sessionID, category)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return fmt.Errorf("failed to get existing score: %w", err)
	}

	if existingScore == nil {
		// 新規作成: 絶対値でセット
		if err := s.userWeightScoreRepo.SetScoreWithPromptVersion(userID, sessionID, category, float64(score), promptVersion); err != nil {
			return fmt.Errorf("failed to create score: %w", err)
		}
		log.Printf("[Choice Answer] Created new score: %s = %d\n", category, score)
	} else {
		// 移動平均で更新（直近回答の影響を反映）: 差分を加算
		newScore := math.Round((existingScore.Score*0.7+float64(score)*0.3)*100) / 100
		delta := newScore - existingScore.Score
		// スコアも版も変わらないなら UPDATE しない
		if math.Abs(delta) < 0.005 && (promptVersion == "" || promptVersion == existingScore.PromptVersion) {
			log.Printf("[Choice Answer] Score unchanged: %s = %.2f\n", category, existingScore.Score)
			return nil
		}
		if err := s.userWeightScoreRepo.AddScoreWithPromptVersion(userID, sessionID, category, delta, promptVersion); err != nil {
			return fmt.Errorf("failed to update score: %w", err)
		}
		log.Printf("[Choice Answer] Updated score: %s = %.2f (average)\n", category, newScore)
	}

	return nil
}

// RecalculateChatSession は保存済みの質問・回答だけからチャットスコアを再構築する。
// 書き込みは呼び出し側が同一トランザクションで置き換える。
//
// ライブ採点（scoreAnswer）とは別の実装なので、同じ入力で同じ値になることを
// chat_score_recalculation_test.go で突き合わせている。職種の選択状態（jobRoleSet）は
// 履歴から復元できないので false を渡す。precheckHuman が現状未使用なので値は変わらない。
func (s *ChatService) RecalculateChatSession(ctx context.Context, userID uint, sessionID string) (map[string]float64, error) {
	ctx = s.withPIIGuard(ctx, userID)
	messages, err := s.chatMessageRepo.FindBySessionIDForUser(sessionID, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to load chat session for recalculation: %w", err)
	}
	// 保存軸が無い質問は、ライブ採点（processChoiceAnswer）と同じく AI 生成の質問のテンプレートから軸を引く（B2）
	var aiQuestions []models.AIGeneratedQuestion
	if s.aiGeneratedQuestionRepo != nil {
		if aiQuestions, err = s.aiGeneratedQuestionRepo.FindByUserAndSession(userID, sessionID); err != nil {
			return nil, fmt.Errorf("failed to load ai questions for recalculation: %w", err)
		}
	}

	scores := make(map[string]float64)
	for i, message := range messages {
		if message.Role != "user" {
			continue
		}
		if i+1 < len(messages) && messages[i+1].Role == "assistant" &&
			isValidationFeedbackMessage(messages[i+1].Content) {
			continue
		}
		question, category := lastQuestionForScoring(messages[:i+1])
		// 希望（分野・勤務地）への答えは診断の回答ではないので採点しない（SOCAIAGENT-850）
		if strings.TrimSpace(question) == "" || shared.IsPreferenceQuestion(question) || (category == "" && s.isJobSelectionQuestion(question)) {
			continue
		}
		if category == "" {
			category = templateCategoryForQuestion(aiQuestions, question)
		}
		if category == "" {
			// 軸が決まらない回答は推測しない（B2）。推測が外れると、置換で元の軸のスコアが消える。
			// 回答だけ飛ばしても、置換でセッションのチャット行が入れ替わるので元のスコアが消える。
			// セッションごと再計算しない（呼び出し側がスコアを残して計算版だけ進める）。
			return nil, ErrRecalculationAxisUnknown
		}

		resolved := ResolveChoiceAnswer(question, message.Content)
		var result HumanScoreResult
		scoreInput := message.Content
		if resolved.IsChoice && s.isChoiceAnswer(resolved.Letter) {
			result = s.answerEvaluator.EvaluateHumanScoring(question, resolved.Letter, true, false, nil)
			if result.Action != PrecheckScore {
				continue
			}
			result.Score, _ = AdjustChoiceAxisScore(result.Score, resolved.Reason)
		} else {
			if resolved.IsFreeText {
				scoreInput = resolved.Text
			}
			result = s.answerEvaluator.EvaluateHumanScoringWithContext(ctx, question, scoreInput, false, false, nil)
			if result.LLMUnavailable {
				// LLM 障害中の値で確定させない（B3）。呼び出し側は保存せず、計算版も進めない
				return nil, ErrRecalculationLLMUnavailable
			}
			if result.Action == PrecheckSkip || result.Action == PrecheckIgnore {
				continue
			}
			result = floorEngagedShortScore(scoreInput, result)
		}
		if result.Score <= 0 {
			continue
		}

		if current, exists := scores[category]; exists {
			scores[category] = math.Round((current*0.7+float64(result.Score)*0.3)*100) / 100
		} else {
			scores[category] = float64(result.Score)
		}
	}
	return scores, nil
}

// ErrRecalculationAxisUnknown は、保存軸もテンプレートの軸も無い回答があり、再計算できないこと（#1770 B2）。
var ErrRecalculationAxisUnknown = errors.New("answer axis is unknown for recalculation")

// ErrRecalculationLLMUnavailable は、再計算で LLM の評価が必要な回答があったのに LLM が使えなかったこと（#1770 B3）。
var ErrRecalculationLLMUnavailable = errors.New("llm unavailable during recalculation")

// templateCategoryForQuestion は、質問文に一致する AI 生成の質問のテンプレートの軸を返す。
// ライブ採点（processChoiceAnswer）と同じ照合（後ろから探し、含む・含まれる）。見つからなければ空。
func templateCategoryForQuestion(aiQuestions []models.AIGeneratedQuestion, question string) string {
	head := strings.Split(question, "\n")[0]
	for i := len(aiQuestions) - 1; i >= 0; i-- {
		if strings.Contains(question, aiQuestions[i].QuestionText) || strings.Contains(aiQuestions[i].QuestionText, head) {
			if aiQuestions[i].Template != nil {
				return aiQuestions[i].Template.Category
			}
			return ""
		}
	}
	return ""
}

// isChoiceAnswer 選択肢回答かどうかを判定
func (s *ChatService) isChoiceAnswer(answer string) bool {
	answer = strings.ToUpper(strings.TrimSpace(answer))
	// A-E または 1-5 の形式
	return answer == "A" || answer == "B" || answer == "C" || answer == "D" || answer == "E" ||
		answer == "1" || answer == "2" || answer == "3" || answer == "4" || answer == "5"
}

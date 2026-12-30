package chat

import (
	"Backend/internal/logsafe"
	"Backend/internal/models"
	"Backend/internal/services/prompts"
	"Backend/internal/usagectx"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"slices"
	"strings"
	"unicode"
)

// isValidationFeedbackMessage: 無効回答の警告・強制終了メッセージか。
// これらを「直近の質問」と誤認すると、再回答が職種選択扱いなどになり連鎖で無効になる。
// 回答が質問に沿っていないときの案内文。
//
// 文面の方針:
//   - 「書かれた内容にはお答えできません」と断じるのをやめた。
//     受け取れなかったのは系の側なので、そう書く。学生に非があるように読ませない。
//   - 「（1/3回目の警告）」という数え上げもやめた。警告の回数を突きつけられる形は
//     指導や処分に見え、答えにくい質問で詰まっているだけの学生を追い込む。
//     終了が近いことは、回数ではなく「次も同じなら終了する」と事実で伝える。
//   - 次にできることを必ず添える（選択肢から選ぶ／先生に相談する）。
//
// マーカーは画面側の判定とも一致させる必要がある。
// frontend/components/mui-chat/utils.ts の isValidationFeedbackMessage と、
// frontend/components/mui-chat/components/ChatMessageList.tsx が同じ文字列を見ている。
// 変えるときは3か所まとめて変えること。
const (
	validationMarkerRetry      = "質問に沿った内容でもう一度お願いします"
	validationMarkerTerminated = "このチャットを終了しました"
	// 「その他」を記号だけで選んだときの案内。無効回答ではないので別の目印にする。
	//
	// 部分一致で判定するので、短くすると通常の質問と衝突する。
	// 「内容も書いて送ってください」だけだと、AI が自由記述を促す文を
	// 質問末尾に付けた場合に、その質問が案内として読み飛ばされ、
	// 採点対象から外れて画面にも古い選択肢が残る。文ごと目印にする。
	validationMarkerOtherNeedsText = "「その他」を選んだときは、内容も書いて送ってください"
)

// validationMarkers は判定に使う目印。
//
// 旧文言も残す。既存セッションの DB には旧文言のまま保存されており、
// 落とすと過去の警告が「直近の質問」として拾われ、選択肢の復元が壊れる。
// 新規に生成することはもう無いので、保存済みデータが流れ切るまでの互換用。
var validationMarkers = []string{
	validationMarkerRetry,
	validationMarkerTerminated,
	validationMarkerOtherNeedsText,
	// 旧文言（2026-10 以前に保存されたもの）
	"書かれた内容にはお答えできません",
	"質問と関係のない内容が3回続いた",
}

// validationRetryMessage は1〜2回目の案内。残り1回のときだけ終了が近いことを添える。
func validationRetryMessage(invalidCount, limit int) string {
	msg := "いまの質問に対する答えとして受け取れませんでした。" +
		validationMarkerRetry +
		"。選択肢が出ているときは、そこから選んでも大丈夫です。"
	if invalidCount >= limit-1 {
		msg += "次も同じだと、このチャットは一度終了します。"
	}
	return msg
}

// validationOtherNeedsTextMessage は「その他」を記号だけで選んだときの案内。
// 無効回答として数えないので、打ち切りの予告は付けない。
func validationOtherNeedsTextMessage() string {
	return validationMarkerOtherNeedsText + "。ほかの選択肢から選び直しても大丈夫です。"
}

// validationTerminatedMessage は打ち切りの案内。
func validationTerminatedMessage() string {
	return "うまく受け取れないまま続いたため、" + validationMarkerTerminated +
		"。新しく始めれば最初からやり直せます。" +
		"答えにくい質問が続くときは、先生にも相談してみてください。"
}

func isValidationFeedbackMessage(content string) bool {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return false
	}
	for _, marker := range validationMarkers {
		if strings.Contains(trimmed, marker) {
			return true
		}
	}
	return false
}

// findLastAssistantQuestionMessage: 警告・終了メッセージを飛ばし、履歴上の直近の
// 質問メッセージを返す。本文だけでなく出題時に保存した評価軸も要るときに使う。
func findLastAssistantQuestionMessage(history []models.ChatMessage) *models.ChatMessage {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role != "assistant" {
			continue
		}
		content := history[i].Content
		if isValidationFeedbackMessage(content) {
			continue
		}
		if isQuestion(content) {
			return &history[i]
		}
	}
	return nil
}

// lastQuestionForScoring は採点に使う質問文と、出題時に保存した評価軸を返す。
//
// 警告・案内メッセージを飛ばすのが要点。飛ばさないと、案内の直後の回答が
// 案内文を質問として採点してしまう。案内文は軸を持たないので、軸は本文からの
// 推測になり既定の技術志向へ落ちる（回答と無関係な軸に点が入る）。
// 回答の検証・選択肢の解決は既に findLastAssistantQuestion を見ているので、
// 採点側も同じ基準に揃える。
//
// 質問として判定できる assistant メッセージが無い履歴では、従来どおり
// 直近の assistant メッセージに落ちる。
func lastQuestionForScoring(history []models.ChatMessage) (content, category string) {
	if msg := findLastAssistantQuestionMessage(history); msg != nil {
		return msg.Content, msg.WeightCategory
	}
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "assistant" {
			return history[i].Content, history[i].WeightCategory
		}
	}
	return "", ""
}

// findLastAssistantQuestion: 警告・終了メッセージを飛ばし、履歴上の直近の質問文を返す。
// 見つからない場合は空文字（呼び出し側で初回職種選択フォールバック）。
func findLastAssistantQuestion(history []models.ChatMessage) string {
	if msg := findLastAssistantQuestionMessage(history); msg != nil {
		return msg.Content
	}
	return ""
}

// 履歴に質問が無い初回などは、職種選択を期待する。
const defaultFirstQuestion = "どのようなIT職種に興味がありますか？"

// 埋め込みの類似度がこの値以上なら、質問に沿った回答とみなす。
// 閾値は運用で調整。0.30 を採用（緩めに設定して誤検知を抑える）。
const embeddingSimilarityThreshold = 0.30

// checkAnswerValidity: 直近の assistant メッセージが質問かを判定し、ユーザー入力がその質問に対する有効な回答かを判定する。
// 無効な場合はアシスタントの「書かれた内容にはお答えできません」メッセージを保存して true を返す。
// 3回連続で無効な場合はセッションを強制終了する。
// 戻り値: handled(bool) - true の場合は処理を終了してよい、response(string) - 保存したアシスタント応答（ある場合）、error
func (s *ChatService) checkAnswerValidity(ctx context.Context, history []models.ChatMessage, userMessage string, userID uint, sessionID string) (bool, string, error) {
	// 警告メッセージを飛ばして実質の質問を特定する（1回ミス後の再回答が別質問扱いになるのを防ぐ）
	questionText := findLastAssistantQuestion(history)
	if questionText == "" {
		questionText = defaultFirstQuestion
	}

	// 「その他（自由記述）」を記号だけで選んだ場合。
	//
	// 書かれた内容が無いので採点も進捗もできない。そのまま通すと、質問だけ進んで
	// フェーズがいつまでも完了しない。かといって無効回答として数えると、
	// 「その他」を押しただけで3回の打ち切りに近づいてしまう。
	// カウントには触れず、書き方だけ伝えて同じ質問に留める。
	if isEmptyOtherChoiceAnswer(questionText, userMessage) {
		log.Printf("[Validation] Empty 'other' choice answer: chars=%d\n", logsafe.Chars(userMessage))
		assistantText := validationOtherNeedsTextMessage()
		if err := s.saveAssistantMessage(sessionID, userID, assistantText); err != nil {
			return true, "", fmt.Errorf("failed to save assistant message for empty other choice: %w", err)
		}
		return true, assistantText, nil
	}

	if s.isAnswerValid(ctx, questionText, userMessage) {
		// 有効な回答と判断 -> カウントをリセットして既存の処理に進める
		log.Printf("[Validation] Valid answer detected, resetting invalid count for session: %s\n", sessionID)
		if err := s.sessionValidationRepo.ResetInvalidCount(sessionID); err != nil {
			log.Printf("Warning: failed to reset invalid count: %v\n", err)
		}
		return false, "", nil
	}

	return s.rejectInvalidAnswer(sessionID, userID, userMessage)
}

// isAnswerValid はユーザー入力が質問に対する有効な回答かを判定する。
// AI 判定が失敗したときは、isLikelyAnswer の基本的な検証に倒す。
func (s *ChatService) isAnswerValid(ctx context.Context, questionText, userMessage string) bool {
	isValid, err := s.validateAnswerRelevance(ctx, questionText, userMessage)
	if err != nil {
		log.Printf("[Validation] AI validation failed: %v, using basic validation\n", err)
		isValid = isLikelyAnswer(userMessage, questionText)
		log.Printf("[Validation] Basic validation result: %v chars=%d\n", isValid, logsafe.Chars(userMessage))
	} else {
		log.Printf("[Validation] AI validation result: %v chars=%d\n", isValid, logsafe.Chars(userMessage))
	}
	return isValid
}

// rejectInvalidAnswer は無効な回答を数え、警告か打ち切りの案内を保存する。
// 3回目の無効回答ではセッションを強制終了する。
func (s *ChatService) rejectInvalidAnswer(sessionID string, userID uint, userMessage string) (bool, string, error) {
	log.Printf("[Validation] Invalid answer detected chars=%d\n", logsafe.Chars(userMessage))
	validation, err := s.sessionValidationRepo.IncrementInvalidCount(sessionID)
	if err != nil {
		return true, "", fmt.Errorf("failed to increment invalid count: %w", err)
	}
	log.Printf("[Validation] Invalid count incremented to: %d/3\n", validation.InvalidAnswerCount)

	var assistantText string
	if validation.InvalidAnswerCount >= 3 {
		// 3回目の無効回答 -> セッションを強制終了
		if err := s.sessionValidationRepo.TerminateSession(sessionID); err != nil {
			log.Printf("Warning: failed to terminate session: %v\n", err)
		}
		assistantText = validationTerminatedMessage()
	} else {
		// 1-2回目の無効回答 -> 警告メッセージ
		assistantText = validationRetryMessage(validation.InvalidAnswerCount, 3)
	}

	if err := s.saveAssistantMessage(sessionID, userID, assistantText); err != nil {
		return true, "", fmt.Errorf("failed to save assistant message for invalid answer: %w", err)
	}
	return true, assistantText, nil
}

// saveAssistantMessage はアシスタントの案内メッセージを保存する。
func (s *ChatService) saveAssistantMessage(sessionID string, userID uint, content string) error {
	return s.chatMessageRepo.Create(&models.ChatMessage{
		SessionID: sessionID,
		UserID:    userID,
		Role:      "assistant",
		Content:   content,
	})
}

// validateAnswerRelevance: 回答が質問に沿っているかを判定（文章系はキーワードベースで柔軟に判定）
func (s *ChatService) validateAnswerRelevance(ctx context.Context, question, answer string) (bool, error) {
	if isTextBasedQuestion(question) {
		return s.validateTextAnswer(ctx, question, answer), nil
	}
	if acceptsChoiceAnswerLocally(question, answer) {
		return true, nil
	}
	log.Printf("[Validation] Choice-based question detected, using AI validation\n")
	return s.askAIAnswerValidity(ctx, question, answer)
}

// validateTextAnswer は文章系の質問への回答を判定する。
// 可能であれば埋め込みベースの意味的類似度で、できなければ isLikelyAnswer で判定する。
func (s *ChatService) validateTextAnswer(ctx context.Context, question, answer string) bool {
	// AIクライアントが無い場合は既存のキーワードベースフォールバック
	if s.aiClient == nil {
		log.Printf("[Validation] Text-based question detected, using keyword-based validation\n")
		return isLikelyAnswer(answer, question)
	}

	cos, ok := s.answerSimilarity(ctx, question, answer)
	if !ok {
		return isLikelyAnswer(answer, question)
	}
	if cos >= embeddingSimilarityThreshold {
		return true
	}
	// 埋め込み不一致でも実質的な回答なら受理（誤字修正の再送・観点ズレを過剰に落とさない）
	if isLikelyAnswer(answer, question) {
		log.Printf("[Validation] Embedding below threshold but fallback accepted\n")
		return true
	}
	return false
}

// answerSimilarity は質問と回答の埋め込みのコサイン類似度を返す。
// 埋め込みを取れない、またはベクトルがゼロのときは ok=false。
func (s *ChatService) answerSimilarity(ctx context.Context, question, answer string) (cos float64, ok bool) {
	qText := normalizeQuestionText(question)
	if qText == "" {
		qText = question
	}
	// 埋め込みは回答チェック（chat_answer_check）と別に数える（#1993）
	embCtx := usagectx.WithFeature(ctx, usagectx.FeatureEmbedding)
	qEmb, hit := s.questionEmb.get(qText)
	if !hit {
		var err error
		qEmb, err = s.aiClient.Embedding(embCtx, qText)
		if err != nil {
			log.Printf("[Validation] Embedding error for question: %v\n", err)
			return 0, false
		}
		s.questionEmb.put(qText, qEmb)
	}
	aEmb, err := s.aiClient.Embedding(embCtx, answer) // ai-usage: feature set by answerSimilarity（この関数の先頭で付けている）
	if err != nil {
		log.Printf("[Validation] Embedding error for answer: %v\n", err)
		return 0, false
	}

	cos, ok = cosineSimilarity(qEmb, aEmb)
	if ok {
		log.Printf("[Validation] Embedding cosine similarity=%f\n", cos)
	}
	return cos, ok
}

// cosineSimilarity は a と b のコサイン類似度を返す。どちらかがゼロベクトルなら ok=false。
func cosineSimilarity(a, b []float32) (float64, bool) {
	dot, aNorm, bNorm := 0.0, 0.0, 0.0
	for i := range a {
		va, vb := float64(a[i]), float64(b[i])
		dot += va * vb
		aNorm += va * va
		bNorm += vb * vb
	}
	if aNorm == 0 || bNorm == 0 {
		return 0, false
	}
	return dot / (math.Sqrt(aNorm) * math.Sqrt(bNorm)), true
}

// acceptsChoiceAnswerLocally は選択肢型の質問で、AI を呼ばずに受理できる回答かを返す。
// 記号・ラベル一致、またはその他相当の自由記述（2文字以上）が対象。
func acceptsChoiceAnswerLocally(question, answer string) bool {
	resolved := ResolveChoiceAnswer(question, answer)
	if resolved.IsChoice {
		log.Printf("[Validation] Choice answer matched locally: %s\n", resolved.Letter)
		return true
	}
	if len([]rune(strings.TrimSpace(answer))) >= 2 {
		log.Printf("[Validation] Accepting free-text answer on choice question (その他経路)\n")
		return true
	}
	return false
}

// askAIAnswerValidity は AI に回答の妥当性を判定させる。
func (s *ChatService) askAIAnswerValidity(ctx context.Context, question, answer string) (bool, error) {
	systemPrompt := prompts.AnswerValidationSystemPrompt
	userPrompt := prompts.BuildAnswerValidationUserPrompt(question, answer)

	// temperature=0で安定した判定を行う
	ctx = usagectx.WithFeature(ctx, usagectx.FeatureChatAnswerCheck)
	response, err := s.aiClient.ResponsesWithTemperature(ctx, systemPrompt, userPrompt, 0.0)
	if err != nil {
		return false, fmt.Errorf("AI validation error: %w", err)
	}
	return parseAnswerValidity(response), nil
}

// parseAnswerValidity は AI の判定結果（{"valid": bool}）を読む。
// コードフェンスは除く。JSON として読めなければ無効とみなす。
func parseAnswerValidity(response string) bool {
	response = strings.TrimSpace(response)
	response = strings.TrimPrefix(response, "```json")
	response = strings.TrimPrefix(response, "```")
	response = strings.TrimSuffix(response, "```")
	response = strings.TrimSpace(response)

	// プロンプトの出力形式と同じ定義で読む（SOCAIAGENT-661）
	var result prompts.AnswerValidationOutput
	if err := json.Unmarshal([]byte(response), &result); err != nil {
		// 応答の本文は出さない（回答を引用していると、学生の入力がログに残る）。長さだけを出す
		log.Printf("Warning: Failed to parse AI validation response: %v, chars=%d\n", err, logsafe.Chars(response))
		return false
	}
	return result.Valid
}

// isQuestion: アシスタントのメッセージが「質問」であるか粗く判定する
func isQuestion(text string) bool {
	txt := strings.TrimSpace(text)
	if txt == "" {
		return false
	}
	// 疑問符があれば質問とみなす
	if strings.ContainsAny(txt, "？?") {
		return true
	}
	// 日本語の疑問語・依頼表現が含まれるか確認
	questionWords := []string{
		"どのよう", "どの", "どう", "なぜ", "なに", "何", "いつ", "どれ", "どこ", "どなた", "どんな",
		"〜ますか", "ますか", "でしょうか",
		"教えてください", "教えて下さい", "聞かせてください", "話してください",
	}
	for _, w := range questionWords {
		if strings.Contains(txt, w) {
			return true
		}
	}
	return false
}

func normalizeQuestionText(text string) string {
	questionText := strings.TrimSpace(text)
	if questionText == "" {
		return ""
	}
	// 💡マークなどのヒント部分を除去
	if idx := strings.Index(questionText, "\n\n💡"); idx > 0 {
		questionText = questionText[:idx]
	}
	// 段落末尾の質問文を優先して抽出（前置きが付くケースを考慮）
	parts := strings.Split(questionText, "\n\n")
	for i := len(parts) - 1; i >= 0; i-- {
		part := strings.TrimSpace(parts[i])
		if part == "" {
			continue
		}
		if isQuestion(part) {
			return part
		}
	}
	if isQuestion(questionText) {
		return questionText
	}
	return ""
}

// isTextBasedQuestion: 質問が文章系（具体的なエピソードを求める）かどうかを判定
func isTextBasedQuestion(question string) bool {
	// 選択肢型の質問のパターン
	choicePatterns := []string{
		"A)", "B)", "C)", "D)", "E)",
		"A：", "B：", "C：", "D：", "E：",
		"A、", "B、", "C、", "D、", "E、",
		"1)", "2)", "3)", "4)", "5)",
		"①", "②", "③", "④", "⑤",
		"1〜5", "1～5", "1-5",
		// numbered dot formats (1. , 1．) を選択肢として扱う
		"1.", "2.", "3.", "4.", "5.", "1．", "2．", "3．", "4．", "5．",
	}

	for _, pattern := range choicePatterns {
		if strings.Contains(question, pattern) {
			return false // 選択肢型
		}
	}

	// 文章系の質問のキーワード
	textPatterns := []string{
		"具体的", "エピソード", "経験", "体験",
		"教えてください", "教えて下さい",
		"について話して", "について教えて",
		"どのように", "どんな",
	}

	for _, pattern := range textPatterns {
		if strings.Contains(question, pattern) {
			return true // 文章系
		}
	}

	// デフォルトは文章系として扱う（柔軟に判定）
	return true
}

// answerCheck は isLikelyAnswer の各ルールが共通で使う、回答の下ごしらえ。
type answerCheck struct {
	text     string // 前後の空白を除いた回答
	question string
	length   int    // text の文字数
	stripped string // 小文字化し、空白と末尾の句読点を除いたもの（完全一致の判定用）
}

// answerRule は「条件に当てはまれば valid で決まる」1つの判定。
type answerRule struct {
	reason string
	when   func(c answerCheck) bool
	valid  bool
}

// 無回答として弾く語（stripped との完全一致）。
var noAnswerPatterns = []string{
	"わからない", "分からない", "わかりません", "分かりません",
	"わからないです", "分からないです",
}

// 短くても意味のある応答（stripped との完全一致）。
var shortValidAnswers = []string{
	"はい", "いいえ", "yes", "no", "好き", "嫌い", "得意", "苦手",
	"できる", "できない", "ある", "ない", "する", "しない",
	"うん", "そう", "ええ", "まあ", "そうです", "そうですね",
	"あります", "ないです", "あった", "なかった",
}

// answerRules は isLikelyAnswer のルール表。上から順に評価し、最初に当てはまったものが結果を決める。
// どれにも当てはまらなければ無効（厳格に判断）。
//
// 順序が結果を変える。例えば「十分に長い回答」は、その上の無意味判定
// （同じ文字の連続・ほぼ記号のみ・日本語比率）より後ろに置いてあり、無意味判定が優先される。
// ルールを足す・動かすときは、chat_answer_validator_test.go の表に例を足すこと。
var answerRules = []answerRule{
	// 先に明らかに無意味なパターンを弾く。
	{"同じ文字の連続", func(c answerCheck) bool { return hasLongRepeatedRune(c.text, 5) }, false},
	{"ほぼ記号のみ", func(c answerCheck) bool { return isMostlyPunctuation(c.text) }, false},
	// 日本語文字比率が極端に低く、かつ長さが短い/意味のなさそうな場合は無効。
	{"日本語比率が低くランダム文字列の疑い", func(c answerCheck) bool {
		return c.length >= 6 && japaneseCharRatio(c.text) < 0.25 && !containsITKeyword(c.text)
	}, false},

	// 十分に長い回答（15文字超）は基本的に内容があるとみなす（上の無意味判定は優先）。
	{"十分に長い回答", func(c answerCheck) bool { return c.length > 15 }, true},
	// 選択肢の記号（A, B, 1, 2 など）は有効。
	{"選択肢の記号", func(c answerCheck) bool {
		return c.length <= 3 && strings.ContainsAny(c.text, "ABCDEabcde12345①②③④⑤")
	}, true},
	// 無回答パターンは、短い有効応答より先に判定する。
	{"無回答", func(c answerCheck) bool { return slices.Contains(noAnswerPatterns, c.stripped) }, false},
	{"短い有効な応答", func(c answerCheck) bool { return slices.Contains(shortValidAnswers, c.stripped) }, true},
	// 2文字未満は無効（選択肢記号・短答は上で判定済み）。
	{"2文字未満", func(c answerCheck) bool { return c.length < 2 }, false},
	// 挨拶・感謝などの雑談は無効。
	{"挨拶・雑談", func(c answerCheck) bool { return containsGreeting(c.text) }, false},
	// 職種選択系の質問は短い回答（単語の列挙）を許容する。
	{"キーワードの羅列", func(c answerCheck) bool {
		return !isJobSelectionQuestionText(c.question) && looksLikeKeywordList(c.text)
	}, false},

	{"IT関連キーワードを含む、または5文字以上", func(c answerCheck) bool {
		return containsITKeyword(c.text) || c.length >= 5
	}, true},
	// 質問文から抽出したキーワードと回答に共通語が1つでもあれば回答とみなす（緩和）。
	{"質問と共通する語がある", func(c answerCheck) bool {
		qk := extractKeywords(c.question)
		for w := range extractKeywords(c.text) {
			if qk[w] {
				return true
			}
		}
		return false
	}, true},
}

// isLikelyAnswer: ユーザーの入力が質問に対する「回答らしい」かを判定する簡易ロジック（フォールバック用）
// AI判定が失敗した場合の適度に柔軟なフォールバック。ルールは answerRules にある。
func isLikelyAnswer(answer, question string) bool {
	a := strings.TrimSpace(answer)
	if a == "" {
		return false
	}

	lowered := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(a, " ", ""), "　", ""))
	c := answerCheck{
		text:     a,
		question: question,
		length:   len([]rune(a)),
		stripped: strings.TrimRight(lowered, "。、！？…,.!?・"),
	}
	for _, r := range answerRules {
		if r.when(c) {
			log.Printf("[Validation] Fallback: %s (valid=%v): %s\n", r.reason, r.valid, a)
			return r.valid
		}
	}
	log.Printf("[Validation] Fallback: どのルールにも当てはまらない (valid=false): %s\n", a)
	return false
}

// hasLongRepeatedRune returns true if any rune repeats consecutively >= n times
func hasLongRepeatedRune(s string, n int) bool {
	if n <= 1 {
		return false
	}
	count := 1
	var prev rune
	for i, r := range s {
		if i == 0 {
			prev = r
			continue
		}
		if r == prev {
			count++
			if count >= n {
				return true
			}
		} else {
			count = 1
			prev = r
		}
	}
	return false
}

// japaneseCharRatio returns ratio of runes that are Hiragana/Katakana/CJK
func japaneseCharRatio(s string) float64 {
	if s == "" {
		return 0
	}
	total := 0
	j := 0
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		total++
		if (r >= '\u3040' && r <= '\u30ff') || (r >= '\u4e00' && r <= '\u9faf') || (r >= '\u3400' && r <= '\u4dbf') {
			j++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(j) / float64(total)
}

// isMostlyPunctuation returns true if over 80% of runes are punctuation/symbols
func isMostlyPunctuation(s string) bool {
	total := 0
	p := 0
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		total++
		if unicode.IsPunct(r) || unicode.IsSymbol(r) || strings.ContainsRune("。、！？….,!?・", r) {
			p++
		}
	}
	if total == 0 {
		return false
	}
	return float64(p)/float64(total) >= 0.8
}

// containsITKeyword checks for presence of IT-related keywords
func containsITKeyword(s string) bool {
	lower := strings.ToLower(s)
	itKeywords := []string{
		"エンジニア", "プログラマ", "開発", "インフラ", "セキュリティ",
		"データ", "サイエンティスト", "アプリ", "Web", "モバイル",
		"フロントエンド", "バックエンド", "フルスタック", "DevOps",
		"クラウド", "ネットワーク", "システム", "プロジェクト",
		"技術", "スキル", "経験", "プログラミング", "コード",
		"backend", "frontend", "react", "python", "java", "javascript",
		"typescript", "go", "golang", "aws", "gcp", "azure", "docker",
		"kubernetes", "sql", "mysql", "postgres", "api", "devops",
	}
	for _, k := range itKeywords {
		if strings.Contains(s, k) || strings.Contains(lower, strings.ToLower(k)) {
			return true
		}
	}
	return false
}

func looksLikeKeywordList(answer string) bool {
	normalized := strings.TrimSpace(answer)
	if normalized == "" {
		return false
	}
	if containsSentenceHint(normalized) {
		return false
	}

	tokens := strings.FieldsFunc(normalized, func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '\r', '、', ',', '・', '/', '／', '|':
			return true
		default:
			return false
		}
	})

	return len(tokens) >= 2
}

func containsSentenceHint(s string) bool {
	hints := []string{
		"です", "ます", "ました", "した", "して", "してい", "してる",
		"いる", "ある", "なる", "たい", "たく", "と思う", "と考え", "と感じ",
		"なりたい", "したい", "つもり", "予定",
		"ので", "ため", "から", "として", "について",
	}
	for _, hint := range hints {
		if strings.Contains(s, hint) {
			return true
		}
	}
	return strings.ContainsAny(s, "。？！?!")
}

func isJobSelectionQuestionText(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	// 職種・興味の明示。これだけで職種選択とみなしてよい。
	primary := []string{
		"職種", "IT職種", "どの職種",
		"興味がありますか", "興味の方向", "どれに興味",
		"まだ決めていない", "番号で答えても",
		"好きな作業", "どんな作業", "作業が好き",
	}
	for _, keyword := range primary {
		if strings.Contains(text, keyword) {
			return true
		}
	}

	// 「選んでください」「近いですか」は通常の面接MCQにも出るため、
	// 職種・役割の文脈があるときだけ職種選択とみなす。
	selectionCue := strings.Contains(text, "選んでください") ||
		strings.Contains(text, "どれが近い") ||
		strings.Contains(text, "近いですか") ||
		strings.Contains(text, "一番近い")
	if !selectionCue {
		return false
	}
	return containsJobSelectionContext(text)
}

// containsJobSelectionContext: 職種clarification系の選択質問かどうかを文脈語で判定する。
// 「開発」「データ」など経験談MCQにも出る語は入れない（誤って職種判定に再突入するのを防ぐ）。
func containsJobSelectionContext(text string) bool {
	cues := []string{
		"職種", "興味", "まだ決めていない",
		"エンジニア", "営業", "マーケ", "人事", "デザイナー",
		"作業が好き", "好きな作業", "どんな作業",
		"どの分野", "どの領域", "キャリアの方向", "仕事の向き",
		"役割", "ポジション",
	}
	for _, cue := range cues {
		if strings.Contains(text, cue) {
			return true
		}
	}
	return false
}

// containsGreeting: 短い回答が挨拶・了承のみで構成されているかを判定する。
// 長い回答（15文字超）は本文があるとみなし false を返す。
func containsGreeting(s string) bool {
	trimmed := strings.TrimSpace(s)
	// 長い回答は挨拶のみとはみなさない
	if len([]rune(trimmed)) > 15 {
		return false
	}
	l := strings.ToLower(trimmed)
	// 完全一致で判定するパターン（誤検知を防ぐため部分一致不使用）
	exactGreetings := []string{
		"こんにちは", "こんばんは", "おはよう", "ありがとう", "ありがとうございます",
		"了解", "わかった", "わかりました", "よろしく", "ありがとうござい",
		"ok", "オッケー",
	}
	for _, g := range exactGreetings {
		if l == strings.ToLower(g) {
			return true
		}
	}
	return false
}

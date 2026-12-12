package shared

import (
	"strings"

	"Backend/internal/models"
)

// 本人の希望（分野・勤務地）の聞き取りの質問の書き出し（SOCAIAGENT-850。質問は chat が作る）。
// これで始まる質問への答えは診断の回答ではない。チャット・分析・品質チェックが同じ判定を使うので、ここに置く
// （analysis から chat を import すると、テストで import の循環になる）。
const (
	PreferenceLeadConfirm       = "最初の内容から、希望をこう受け取りました。"
	PreferenceLeadConfirmAnswer = "回答から、希望をこう受け取りました。"
	PreferenceLeadConfirmAgain  = "「合っている」か「直す」で答えてください。"
	PreferenceLeadIndustry      = "事業の分野で希望はありますか？"
	PreferenceLeadLocation      = "働きたい地域の希望はありますか？"
	PreferenceLeadRetry         = "読み取れませんでした。"
)

var preferenceQuestionLeads = []string{
	PreferenceLeadConfirm, PreferenceLeadConfirmAnswer, PreferenceLeadConfirmAgain,
	PreferenceLeadIndustry, PreferenceLeadLocation, PreferenceLeadRetry,
}

// IsPreferenceQuestion は、希望の聞き取りの質問か（職種の聞き直しは職種の質問なので含めない）。
func IsPreferenceQuestion(content string) bool {
	for _, lead := range preferenceQuestionLeads {
		if strings.HasPrefix(content, lead) {
			return true
		}
	}
	return false
}

// DiagnosisMessages は、会話から希望の質問とその答えを除いたもの。
// 希望への答えは診断の回答ではないので、回答数・品質チェック・要約・質問生成の材料にしない。
// 答えは「直前の assistant が希望の質問か」で見分ける（相談の最初の自由入力や職種の答えは残る）。
func DiagnosisMessages(history []models.ChatMessage) []models.ChatMessage {
	out := make([]models.ChatMessage, 0, len(history))
	lastAssistant := ""
	for _, msg := range history {
		switch msg.Role {
		case "assistant":
			lastAssistant = msg.Content
			if IsPreferenceQuestion(msg.Content) {
				continue
			}
		case "user":
			if IsPreferenceQuestion(lastAssistant) {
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

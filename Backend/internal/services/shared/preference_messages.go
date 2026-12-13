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
	return diagnosisMessagesFrom(history, 0)
}

// DiagnosisWindow は、直近 n 件から希望の質問と答えを除いたもの。recent は n+1 件取得したものを渡す。
// 窓の先頭が希望への答えのとき、その質問は窓の外にある。1件前まで見て見分けてから、先頭の1件を落とす。
func DiagnosisWindow(recent []models.ChatMessage, n int) []models.ChatMessage {
	return diagnosisMessagesFrom(recent, max(0, len(recent)-n))
}

// diagnosisMessagesFrom は、history[from:] から希望の質問と答えを除く。history[:from] は直前の質問を見るためだけに使う。
func diagnosisMessagesFrom(history []models.ChatMessage, from int) []models.ChatMessage {
	out := make([]models.ChatMessage, 0, len(history)-from)
	lastAssistant := ""
	for i, msg := range history {
		skip := false
		switch msg.Role {
		case "assistant":
			lastAssistant = msg.Content
			skip = IsPreferenceQuestion(msg.Content)
		case "user":
			skip = IsPreferenceQuestion(lastAssistant)
		}
		if i >= from && !skip {
			out = append(out, msg)
		}
	}
	return out
}

// DiagnosisUserTexts は、要約の LLM に渡す本人の発言（希望への答えと空の発言を除く）。
// recent は n+1 件取得したもの（DiagnosisWindow と同じ）。
func DiagnosisUserTexts(recent []models.ChatMessage, n int) []string {
	var texts []string
	for _, m := range DiagnosisWindow(recent, n) {
		if m.Role == "user" && strings.TrimSpace(m.Content) != "" {
			texts = append(texts, m.Content)
		}
	}
	return texts
}

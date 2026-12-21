package config

import (
	"os"
	"strconv"
	"strings"
)

// 複数の層で読まれる環境変数の取得口。呼び出し時に毎回読むので t.Setenv で差し替えられる。

// IsProduction は APP_ENV が production のとき true。
func IsProduction() bool { return os.Getenv("APP_ENV") == "production" }

// RAGReviewURL は RAG サービスのベース URL(前後の空白を除く)。未設定なら空文字。
func RAGReviewURL() string { return strings.TrimSpace(os.Getenv("RAG_REVIEW_URL")) }

// 秘密鍵は前後の空白を除かず、そのまま返す。検証側(LoadConfig → middleware)は os.Getenv の
// 値をそのまま使うため、ここだけ除くと末尾に改行がある環境で発行したトークンが検証で全部落ちる。
// TOKEN_ENCRYPTION_KEY も、除くと既に暗号化して保存したトークンを復号できなくなる。
func UserSecret() string         { return os.Getenv("USER_SECRET") }
func AdminSecret() string        { return os.Getenv("ADMIN_SECRET") }
func TokenEncryptionKey() string { return os.Getenv("TOKEN_ENCRYPTION_KEY") }

// IntegrationAPIEnabled は学校向け外部 API（/api/integrations/*）を開くか（SOCAIAGENT-857）。既定は閉じている（404）。
func IntegrationAPIEnabled() bool { return boolEnv("INTEGRATION_API_ENABLED", false) }

// IntegrationTokenSecret は外部 API のアクセストークンの署名鍵（SOCAIAGENT-857）。
// 学生 JWT などと同じ値なら未設定として扱う（鍵を分けることが混用防止の本体のため）。
// 未設定ならトークン発行と Bearer 認証は 503 で閉じる（API キーは使える）。
func IntegrationTokenSecret() string {
	v := os.Getenv("INTEGRATION_TOKEN_SECRET")
	for _, other := range []string{"USER_SECRET", "ADMIN_SECRET", "COMPANY_USER_SECRET", "SERVICE_SECRET", "OAUTH_STATE_SECRET"} {
		if v != "" && v == os.Getenv(other) {
			return ""
		}
	}
	return v
}

// firstEnv は最初に空でない(空白除去後の)値を返す。すべて空なら空文字。
func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

// boolEnv は ParseBool できる値ならそれを、未設定・不正値なら def を返す。
func boolEnv(key string, def bool) bool {
	if b, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(key))); err == nil {
		return b
	}
	return def
}

// --- 費用アラートの通知先 ---

func RealtimeAlertSlackWebhookURL() string { return firstEnv("REALTIME_ALERT_SLACK_WEBHOOK_URL") }

// OpenAICostAlertSlackWebhookURL は OpenAI 費用アラートの Slack 通知先。未設定なら Realtime 用に倒す。
func OpenAICostAlertSlackWebhookURL() string {
	return firstEnv("OPENAI_COST_ALERT_SLACK_WEBHOOK_URL", "REALTIME_ALERT_SLACK_WEBHOOK_URL")
}

func OpenAICostAlertDiscordWebhookURL() string {
	return firstEnv("OPENAI_COST_ALERT_DISCORD_WEBHOOK_URL")
}

func CompanySearchAlertSlackWebhookURL() string {
	return firstEnv("COMPANY_SEARCH_ALERT_SLACK_WEBHOOK_URL")
}

func CompanySearchAlertDiscordWebhookURL() string {
	return firstEnv("COMPANY_SEARCH_ALERT_DISCORD_WEBHOOK_URL")
}

// --- 月次上限の強制 ---

// ContactNotifyEmails はお問い合わせを知らせる運営のアドレス（カンマ区切り）。未設定なら空（SOCAIAGENT-895）。
func ContactNotifyEmails() []string {
	var out []string
	for _, p := range strings.Split(os.Getenv("CONTACT_NOTIFY_EMAILS"), ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// CompanySearchBudgetEnforce は企業検索の月次上限を強制するか(既定 true)。
func CompanySearchBudgetEnforce() bool { return boolEnv("COMPANY_SEARCH_BUDGET_ENFORCE", true) }

// InterviewBudgetEnforce は面接の月次上限を強制するか(既定 false = 監視のみ)。
func InterviewBudgetEnforce() bool { return boolEnv("INTERVIEW_BUDGET_ENFORCE", false) }

// --- プロンプト版・A/B ---

// PromptVersion は工程ごとのプロンプト版(PROMPT_VERSION_<STAGE>)。未設定なら空文字。
func PromptVersion(stage string) string {
	return firstEnv("PROMPT_VERSION_" + strings.ToUpper(stage))
}

// GlobalPromptVersion は全工程共通のプロンプト版(PROMPT_VERSION)。
func GlobalPromptVersion() string { return firstEnv("PROMPT_VERSION") }

// PromptABSpec は工程の A/B 設定(PROMPT_AB_<STAGE>)の生の文字列。
func PromptABSpec(stage string) string { return firstEnv("PROMPT_AB_" + strings.ToUpper(stage)) }

// --- OpenAI モデル名の上書き(空なら呼び出し側の既定値を使う) ---

func OpenAIWhisperModel() string { return os.Getenv("OPENAI_WHISPER_MODEL") }
func OpenAITTSModel() string     { return os.Getenv("OPENAI_TTS_MODEL") }

// TTSProvider は面接の読み上げの提供元（TTS_PROVIDER。小文字にそろえる）。
// "polly" なら Amazon Polly、それ以外・未設定なら OpenAI（SOCAIAGENT-999）。
func TTSProvider() string { return strings.ToLower(firstEnv("TTS_PROVIDER")) }

// MatchingReasonUseAI はマッチング理由を AI で生成するか(true / 1 / yes。既定 false)。
func MatchingReasonUseAI() bool {
	v := firstEnv("MATCHING_REASON_USE_AI")
	return strings.EqualFold(v, "true") || v == "1" || strings.EqualFold(v, "yes")
}

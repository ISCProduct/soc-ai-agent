package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// AI 呼び出しとバッチの期限（SOCAIAGENT-656）。値は staging の実測を見て環境変数で変えられるようにする。
// 既定値は Notion の PRD の推奨（面接レポート 10分・SSE の無通信 60秒）に合わせた。
const (
	DefaultInterviewReportTimeout     = 10 * time.Minute
	DefaultCrawlCompanyTimeout        = 5 * time.Minute
	DefaultResumeRAGStreamIdleTimeout = 60 * time.Second
	DefaultResumeRAGStreamTimeout     = 3 * time.Minute
)

// InterviewReportTimeout は面接レポート1件の生成全体の締切。個々の LLM 呼び出しの上限（2分）とは別で、
// 作り直し・ローカル採点・スコア反映まで含めた全体にかける。
func InterviewReportTimeout() time.Duration {
	return secondsEnv("INTERVIEW_REPORT_TIMEOUT_SECONDS", DefaultInterviewReportTimeout)
}

// CrawlCompanyTimeout は企業クロールのバッチで、1社の取得（基本情報・求人・人物像）にかける上限。
func CrawlCompanyTimeout() time.Duration {
	return secondsEnv("CRAWL_COMPANY_TIMEOUT_SECONDS", DefaultCrawlCompanyTimeout)
}

// CrawlBatchMaxCostUSD は企業クロールの1回のバッチで使ってよい AI の費用（USD）。
// 0 以下（既定）は上限なし。金額は未決（PRD の未決事項2）なので、決まるまでは有効にしない。
func CrawlBatchMaxCostUSD() float64 {
	raw := strings.TrimSpace(os.Getenv("CRAWL_BATCH_MAX_COST_USD"))
	if raw == "" {
		return 0
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v <= 0 {
		return 0
	}
	return v
}

// ResumeRAGStreamIdleTimeout は職務経歴書レビューの RAG ストリームで、無通信を許す長さ。
// 超えたら切断する（接続だけ保持して何も送らない状態で goroutine と接続が残らないように）。
func ResumeRAGStreamIdleTimeout() time.Duration {
	return secondsEnv("RESUME_RAG_STREAM_IDLE_SECONDS", DefaultResumeRAGStreamIdleTimeout)
}

// ResumeRAGStreamTimeout は職務経歴書レビューの RAG ストリーム全体の上限。
// 送り続けていても、これを超えたら切断する。
func ResumeRAGStreamTimeout() time.Duration {
	return secondsEnv("RESUME_RAG_STREAM_TIMEOUT_SECONDS", DefaultResumeRAGStreamTimeout)
}

// secondsEnv は秒数の環境変数を読む。未設定・不正・0 以下なら def。
func secondsEnv(key string, def time.Duration) time.Duration {
	return time.Duration(getIntOrDefault(key, int(def/time.Second))) * time.Second
}

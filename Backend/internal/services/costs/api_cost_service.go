package costs

import (
	"Backend/internal/models"
	openaiPkg "Backend/internal/openai"
	"Backend/internal/repositories"
	"Backend/internal/safego"
	"Backend/internal/services/shared"
	"context"
	"log"
	"strings"
	"time"
)

// APICostService はAPIコスト記録・集計・月次閾値アラートを担当する
type APICostService struct {
	repo              *repositories.APICallLogRepository
	alertThresholdUSD float64 // 月次閾値（既定 $40）

	alerts monthlyAlertDedup // 同じ月は1回だけ通知する（タスク・デプロイをまたいで。SOCAIAGENT-965）

	// テスト用フック（nil なら本番実装を使う）
	totalCostFn      func() (float64, error)
	modelBreakdownFn func(since time.Time) ([]ModelCostSummary, error)
	notifySlackFn    func(text string) error
	notifyDiscordFn  func(content string) error
}

func NewAPICostService(repo *repositories.APICallLogRepository) *APICostService {
	// OPENAI_COST_ALERT_THRESHOLD_USD を優先、未設定時は旧 API_COST_ALERT_THRESHOLD_USD、最終既定 $40
	threshold := shared.GetFloatEnv("OPENAI_COST_ALERT_THRESHOLD_USD", 0)
	if threshold <= 0 {
		threshold = shared.GetFloatEnv("API_COST_ALERT_THRESHOLD_USD", 40)
	}
	return &APICostService{repo: repo, alertThresholdUSD: threshold, alerts: monthlyAlertDedup{kind: alertKindOpenAICost}}
}

// usageCostUSD は1コールぶんの課金額を返す。
//
// トークン・音声・ツール料の3つを1か所にまとめる。以前はトークンだけを見ており、
// web_search のツール料が丸ごと抜けていた。
func usageCostUSD(u openaiPkg.Usage) float64 {
	cost, _ := usageCostAndBasis(u)
	return cost
}

// usageCostAndBasis は、1コールぶんの課金額と、単価の根拠を同じ計算で返す（#2004）。
// 根拠は記録する時点の単価で決まり、api_call_logs.price_basis に残す。トークン単価表を使った行と、
// 音声の単価（分・文字数）で計算した行（#2224）に付け、ローカル推論の行・トークンが0の行（web_search のツール料だけの行）は空にする。
// 料金の計算と根拠の判定を別々に書くと、片方だけ変わったときに根拠が料金の計算方法と食い違うので、まとめている。
func usageCostAndBasis(u openaiPkg.Usage) (float64, string) {
	// 音声経路（STT/TTS）はトークンが返らない。秒数・文字数から計算する。
	// 音声ではトークン単価表を引かない（引くと「単価表に無い」という実際と違う警告が出る。#2151 のレビュー）
	var cost float64
	basis := ""
	switch {
	case u.AudioSeconds > 0 || u.Characters > 0:
		cost, basis = audioCost(u.Provider, u.Model, u.AudioSeconds, u.Characters)
	case u.PromptTokens+u.CompletionTokens > 0:
		cost, basis = tokenCost(u.Provider, u.Model, u.PromptTokens, u.CompletionTokens)
	}
	// web_search はトークンとは別に1コール単位で課金される。
	// ローカル推論(provider != openai)には存在しないので加算しない。
	if u.WebSearchCalls > 0 && (u.Provider == "" || strings.EqualFold(u.Provider, "openai")) {
		cost += float64(u.WebSearchCalls) * webSearchCostPerCallUSD()
	}
	return cost, basis
}

// LogUsage は非同期でAPIコールログをDBに記録する。
//
// provider / via_fallback を残すのは、この表を「OpenAI への課金額」として
// 使えるようにするため（#1293）。フォールバックの USD 上限は via_fallback だけを
// 集計するので、通常の OpenAI 利用（企業検索など）が保険の予算を食わない。
func (s *APICostService) LogUsage(u openaiPkg.Usage) {
	safego.Go(func() { s.logUsageNow(u) })
}

// logUsageNow は使用量を api_call_logs へ書き、月次の上限を確かめる。書き終えるまで戻らない。
func (s *APICostService) logUsageNow(u openaiPkg.Usage) {
	entry := apiCallLogFromUsage(u, time.Now().UTC())
	// DB への記録が失敗しても Sentry 側の件数は残す
	recordAIUsageMetrics(context.Background(), entry)
	if err := s.repo.Create(entry); err != nil {
		log.Printf("[APICost] failed to log: %v", err)
		return
	}
	s.checkAndNotifyThreshold()
}

// AttachBatchUsage は、手で走らせるバッチ（cmd/*）の AI クライアントに、使用量の記録と
// フォールバックのガードを付ける（#1293・SOCAIAGENT-964）。付けないと AI コスト画面・月次アラート・
// 予算の集計から漏れ、フォールバックも効かない（ガード未注入は fail-closed）。
//
// サーバーと違い、記録は AI の呼び出しの中で書き終える。LogUsage は裏で書くため、
// 最後の呼び出しの直後にバッチが終わると、その記録が落ちる。
func AttachBatchUsage(ai *openaiPkg.Client, repo *repositories.APICallLogRepository) {
	if ai == nil {
		return
	}
	svc := NewAPICostService(repo)
	ai.OnUsage = svc.logUsageNow
	ai.SetFallbackGuard(NewOpenAIFallbackGuard(repo))
}

// apiCallLogFromUsage は使用量を api_call_logs の1行へ変換する。
func apiCallLogFromUsage(u openaiPkg.Usage, calledAt time.Time) *models.APICallLog {
	cost, basis := usageCostAndBasis(u)
	return &models.APICallLog{
		Model:            u.Model,
		PromptTokens:     u.PromptTokens,
		CompletionTokens: u.CompletionTokens,
		TotalTokens:      u.PromptTokens + u.CompletionTokens,
		CostUSD:          cost,
		Provider:         u.Provider,
		ViaFallback:      u.ViaFallback,
		CalledAt:         calledAt,
		// 配賦軸（#1294）。Feature が空の経路は unknown として残し、
		// 「まだ計測できていない経路」を件数で追えるようにする。
		Feature:        featureOrUnknown(u.Feature),
		PromptStage:    promptStageOrUnknown(u.PromptStage),
		PromptVersion:  u.PromptVersion,
		PromptABGroup:  u.PromptABGroup,
		UserID:         u.UserID,
		OrganizationID: u.OrganizationID,
		AudioSeconds:   u.AudioSeconds,
		Characters:     u.Characters,
		WebSearchCalls: u.WebSearchCalls,
		PriceBasis:     basis,
		LatencyMs:      u.LatencyMs,
		CacheHit:       u.CacheHit,
	}
}

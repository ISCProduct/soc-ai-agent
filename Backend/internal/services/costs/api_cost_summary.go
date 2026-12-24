package costs

import (
	"Backend/internal/repositories"
	"Backend/internal/usagectx"
	"context"
	"time"
)

type DailyCostSummary struct {
	Date         string  `json:"date"`
	TotalCostUSD float64 `json:"total_cost_usd"`
	TotalTokens  int64   `json:"total_tokens"`
	CallCount    int64   `json:"call_count"`
}

type MonthlyCostSummary struct {
	Month        string  `json:"month"`
	TotalCostUSD float64 `json:"total_cost_usd"`
	TotalTokens  int64   `json:"total_tokens"`
	CallCount    int64   `json:"call_count"`
}

type ModelCostSummary struct {
	Model        string  `json:"model"`
	TotalCostUSD float64 `json:"total_cost_usd"`
	TotalTokens  int64   `json:"total_tokens"`
	CallCount    int64   `json:"call_count"`
	// PriceBasis は単価の根拠（listed / estimated / inherited / unknown, #2004）。画面で「推定」「別モデル」「単価未登録」を示す。
	// 金額が0のモデル（ローカル推論など、単価を使っていないもの）は空にする。
	PriceBasis string `json:"price_basis,omitempty"`
}

func (s *APICostService) GetDailyCosts(nDays int) ([]DailyCostSummary, error) {
	rows, err := s.repo.DailyCosts(nDays)
	if err != nil {
		return nil, err
	}
	result := make([]DailyCostSummary, len(rows))
	for i, r := range rows {
		result[i] = DailyCostSummary{
			Date:         r.Date,
			TotalCostUSD: r.TotalCostUSD,
			TotalTokens:  r.TotalTokens,
			CallCount:    r.CallCount,
		}
	}
	return result, nil
}

func (s *APICostService) GetMonthlyCosts(nMonths int) ([]MonthlyCostSummary, error) {
	rows, err := s.repo.MonthlyCosts(nMonths)
	if err != nil {
		return nil, err
	}
	result := make([]MonthlyCostSummary, len(rows))
	for i, r := range rows {
		result[i] = MonthlyCostSummary{
			Month:        r.Month,
			TotalCostUSD: r.TotalCostUSD,
			TotalTokens:  r.TotalTokens,
			CallCount:    r.CallCount,
		}
	}
	return result, nil
}

func (s *APICostService) GetModelBreakdown(since time.Time) ([]ModelCostSummary, error) {
	rows, err := s.repo.ModelBreakdown(since)
	if err != nil {
		return nil, err
	}
	result := make([]ModelCostSummary, len(rows))
	for i, r := range rows {
		result[i] = ModelCostSummary{
			Model:        r.Model,
			TotalCostUSD: r.TotalCostUSD,
			TotalTokens:  r.TotalTokens,
			CallCount:    r.CallCount,
		}
		result[i].PriceBasis = summaryPriceBasis(r.Model, r.TotalCostUSD, r.RecordedPriceBasis, r.UnrecordedCalls > 0)
	}
	return result, nil
}

// summaryPriceBasis は内訳の1行に付ける単価の根拠を返す。金額が0の行（ローカル推論など、
// 単価を使っていない行）は空にする。単価表に無いローカルのモデル名が「単価未登録」と出ないようにするため。
// 音声の単価（分・文字数）で課金するモデルは、記録した根拠（#2224）だけを出し、トークン単価表では判定しない
// （トークン単価表を使っていないので「単価未登録」などと出さない。#2151 のレビュー）。根拠を記録する前の
// 音声の行は空のまま（今の単価で判定し直すと、過去の行の単価の状態を正しく表さないため）。
//
// 根拠は、記録した時点の値（api_call_logs.price_basis）を使う（#2004）。recorded は、期間内の行のうち
// 一番注意が必要な根拠（unknown > inherited > estimated > listed）。hasUnrecorded は、トークン単価で計算したのに
// 記録の無い行（price_basis の列を足す前の行）があるか。あるときは、それらを今の単価表で判定し、注意が必要なほうを出す。
// どちらも無ければ、トークン単価を使った行が無いので空にする。デプロイ直後の、古い行と新しい行が
// 混ざる期間に、新しい行だけで「公開価格」と表示して古い行の状態を隠さないため。
func summaryPriceBasis(model string, totalCostUSD float64, recorded string, hasUnrecorded bool) string {
	if totalCostUSD <= 0 {
		return ""
	}
	if isAudioPricedModel(model) {
		// 音声の行そのものは ModelBreakdown の hasUnrecorded に数えない（秒数・文字数のある行は除く）。
		// ただし同じモデル名で、トークンで課金された記録の無い行が期間内にあれば、それはトークン単価表で
		// 判定し、注意が必要なほうを出す（音声の行の記録だけで、トークンの行の状態を隠さない。#2229 のレビュー）。
		if hasUnrecorded {
			if recorded == "" {
				return PriceBasis(model)
			}
			return worsePriceBasis(recorded, PriceBasis(model))
		}
		return recorded
	}
	if recorded == "" {
		// 記録が無く、記録の無いトークンの行も無い ＝ トークン単価を使った行が無い（Web 検索のツール料だけなど）
		if !hasUnrecorded {
			return ""
		}
		return PriceBasis(model)
	}
	if hasUnrecorded {
		return worsePriceBasis(recorded, PriceBasis(model))
	}
	return recorded
}

// priceBasisAttention は、注意が必要な順（大きいほど注意が必要）。
var priceBasisAttention = map[string]int{
	PriceBasisListed:    0,
	PriceBasisEstimated: 1,
	PriceBasisInherited: 2,
	PriceBasisUnknown:   3,
}

// worsePriceBasis は、2つの根拠のうち注意が必要なほうを返す。
func worsePriceBasis(a, b string) string {
	if priceBasisAttention[b] > priceBasisAttention[a] {
		return b
	}
	return a
}

// UsageBreakdownSummary は軸ごとの利用量集計（#1294）。
type UsageBreakdownSummary struct {
	Key           string  `json:"key"`
	TotalCostUSD  float64 `json:"total_cost_usd"`
	TotalTokens   int64   `json:"total_tokens"`
	CallCount     int64   `json:"call_count"`
	AvgLatencyMs  float64 `json:"avg_latency_ms"`
	CacheHitCount int64   `json:"cache_hit_count"`
}

// GetUsageBreakdown は指定軸（機能/プロバイダ/モデル/組織）で利用量を集計する（#1294）。
// 未知の軸はエラーにする。呼び出し元のクエリパラメータをそのまま SQL へ渡さないため。
func (s *APICostService) GetUsageBreakdown(ctx context.Context, since time.Time, dim repositories.BreakdownDimension) ([]UsageBreakdownSummary, error) {
	rows, err := s.repo.UsageBreakdown(ctx, since, dim)
	if err != nil {
		return nil, err
	}
	result := make([]UsageBreakdownSummary, len(rows))
	for i, r := range rows {
		result[i] = UsageBreakdownSummary{
			Key:           r.Key,
			TotalCostUSD:  r.TotalCostUSD,
			TotalTokens:   r.TotalTokens,
			CallCount:     r.CallCount,
			AvgLatencyMs:  r.AvgLatencyMs,
			CacheHitCount: r.CacheHitCount,
		}
	}
	return result, nil
}

func (s *APICostService) GetCurrentMonthTotal() (float64, error) {
	now := time.Now().UTC()
	since := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	return s.repo.TotalCostSince(since)
}

// featureOrUnknown は空の機能名を 'unknown' に寄せる（#1294）。
// DB 側の既定値と一致させ、集計時に空文字と unknown が分かれないようにする。
func featureOrUnknown(feature string) string {
	if feature == "" {
		return usagectx.FeatureUnknown
	}
	return feature
}

func promptStageOrUnknown(stage string) string {
	if stage == "" {
		return usagectx.FeatureUnknown
	}
	return stage
}

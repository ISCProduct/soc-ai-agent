// ── 型定義 ──────────────────────────────────────────────────────────────────
// バックエンド (Backend/internal/services/score_validation_service.go ほか) の
// 実際のレスポンス形式に合わせている。

export type CorrelationReport = {
  rows: Array<{
    category: string
    score_band: string
    total_count: number
    pass_count: number
    pass_rate: number // 0-100
    avg_score: number
  }>
  top_correlated: string[]
  low_correlated: string[]
  total_samples: number
}

export type PhaseMetrics = {
  phases: Array<{
    phase_name: string
    session_count: number
    avg_completion: number // 0-100
    pass_count: number
    pass_rate: number // 0-100
  }>
  overall_pass_rate: number
}

export type CalibrationWeightRow = {
  id: number
  category: string
  version: number
  weight: number
  sample_count: number
  pass_rate: number // 0-100
  correlation: number
  is_active: boolean
  created_at: string
}

export type Variant = {
  id: number
  experiment_name: string
  variant_name: string
  description: string
  traffic_ratio: number
  is_active: boolean
  created_at: string
}

export type VariantResult = {
  variant_name: string
  sample_count: number
  avg_score: number
  pass_rate: number
}

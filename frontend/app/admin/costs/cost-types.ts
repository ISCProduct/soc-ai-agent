import type { InterviewCapacityOrg } from './interview-capacity-orgs'
import type { PriceBasis } from './price-basis-badge'

export type DailyRow = {
  date: string
  total_cost_usd: number
  total_tokens: number
  call_count: number
}

export type MonthlyRow = {
  month: string
  total_cost_usd: number
  total_tokens: number
  call_count: number
}

export type ModelRow = {
  model: string
  total_cost_usd: number
  total_tokens: number
  call_count: number
  /** 単価の根拠（#2004）。金額が0の行には付かない */
  price_basis?: PriceBasis
}

// #1294: 機能別・プロバイダ別・モデル別・組織別の内訳
export type BreakdownRow = {
  key: string
  total_cost_usd: number
  total_tokens: number
  call_count: number
  avg_latency_ms: number
  cache_hit_count: number
}

export const BREAKDOWN_AXES = [
  { value: 'feature', label: '機能別' },
  { value: 'provider', label: '推論先別' },
  { value: 'model', label: 'モデル別' },
  { value: 'organization', label: '学校/企業別' },
] as const

export type BreakdownAxis = (typeof BREAKDOWN_AXES)[number]['value']

export type Summary = {
  current_month_cost_usd: number
  model_breakdown: ModelRow[]
  company_search?: {
    month: string
    count: number
    limit: number
    remaining: number
    enforce: boolean
    exceeded: boolean
  }
  realtime?: {
    current_month_cost_usd: number
    active_connections: number
    user_breakdown: RealtimeUserRow[]
  }
  /** 面接の全体同時数（active=-1 は取得失敗、limit<=0 は無制限） */
  interview_capacity?: {
    active: number
    limit: number
    /** 学校単位の上限（0 以下は学校単位では制限しない） */
    org_limit?: number
    /** 学校別の現在数（多い順、上位N校） */
    orgs?: InterviewCapacityOrg[]
  }
}

export type RealtimeDailyRow = {
  date: string
  total_cost_usd: number
  total_duration_seconds: number
  session_count: number
  user_count: number
  total_input_audio_tokens: number
  total_output_audio_tokens: number
  total_input_text_tokens: number
  total_output_text_tokens: number
}

export type RealtimeUserRow = {
  user_id: number
  total_cost_usd: number
  total_duration_seconds: number
  session_count: number
  total_input_audio_tokens: number
  total_output_audio_tokens: number
  total_input_text_tokens: number
  total_output_text_tokens: number
}

export const DAY_RANGES = [7, 30, 90] as const

export type DayRange = (typeof DAY_RANGES)[number]

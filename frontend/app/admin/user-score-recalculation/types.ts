export type Preview = {
  calculation_version: string
  eligible_sessions: number
  unsupported_sessions: number
  estimated_llm_calls: number
  estimated_cost_usd: number
  cost_estimate_note: string
  active_job: Job | null
}

export type JobStatus = 'running' | 'paused' | 'completed' | 'cancelled'

export type Job = {
  id: number
  calculation_version: string
  status: JobStatus
  total_sessions: number
  processed_sessions: number
  failed_sessions: number
  estimated_cost_usd: number
  last_error?: string
}

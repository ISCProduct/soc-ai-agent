import { companyAuthService } from '@/lib/company/auth'
import type { InterviewStage } from '@/lib/selection-interview'
import type { SchedulingSlot } from '@/lib/scheduling'

// 面接の日程調整（企業。SOCAIAGENT-923）。面接官の Google カレンダーの空き時間から候補を作り、学生に知らせる。

export interface SchedulingRequest {
  id: number
  stage: InterviewStage
  duration_min: number
  status: 'open' | 'confirmed' | 'cancelled'
  interviewer_ids: number[]
  slots: SchedulingSlot[]
  confirmed_slot?: SchedulingSlot
  created_at: string
  confirmed_at?: string
}

export interface CreateSchedulingInput {
  stage: InterviewStage
  duration_min: number
  // ISO 8601（タイムゾーン付き）
  window_from: string
  window_to: string
  interviewer_ids: number[]
}

export interface Interviewer {
  id: number
  name: string
  connected: boolean
}

export interface SchedulingHours {
  // 0=日〜6=土
  weekdays: number[]
  start: string
  end: string
  time_zone: string
}

export const WEEKDAY_LABELS = ['日', '月', '火', '水', '木', '金', '土'] as const

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/api/company-portal${path}`, {
    ...init,
    headers: {
      ...companyAuthService.getAuthHeaders(),
      ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
    },
  })
  if (!res.ok) {
    let message = '日程調整の処理に失敗しました'
    try {
      const body = (await res.json()) as { message?: string; error?: string }
      message = body.message ?? body.error ?? message
    } catch {
      // JSON でなければ既定の文面
    }
    throw new Error(message)
  }
  return (await res.json()) as T
}

export const companySchedulingService = {
  create(applicationId: number, input: CreateSchedulingInput): Promise<SchedulingRequest> {
    return request(`/applications/${applicationId}/scheduling`, { method: 'POST', body: JSON.stringify(input) })
  },
  async latest(applicationId: number): Promise<SchedulingRequest | null> {
    return (await request<{ request: SchedulingRequest | null }>(`/applications/${applicationId}/scheduling`)).request
  },
  async interviewers(): Promise<Interviewer[]> {
    return (await request<{ interviewers: Interviewer[] }>('/scheduling/interviewers')).interviewers ?? []
  },
  hours(): Promise<SchedulingHours> {
    return request('/scheduling/hours')
  },
  saveHours(input: SchedulingHours): Promise<SchedulingHours> {
    return request('/scheduling/hours', { method: 'PATCH', body: JSON.stringify(input) })
  },
}

/** 日付の入力（YYYY-MM-DD）を、日本時間のその日の 0 時の ISO 文字列にする。 */
export function jstDayStart(date: string): string {
  return `${date}T00:00:00+09:00`
}

/** 今日から days 日後の日付（YYYY-MM-DD、日本時間）。 */
export function jstDateAfter(days: number, now: Date = new Date()): string {
  const d = new Date(now.getTime() + 9 * 60 * 60 * 1000 + days * 24 * 60 * 60 * 1000)
  return d.toISOString().slice(0, 10)
}

/** 日付の入力（YYYY-MM-DD）の翌日 0 時（日本時間）の ISO 文字列。期間の終わり（その日を含む）に使う。 */
export function jstDayEnd(date: string): string {
  return new Date(new Date(jstDayStart(date)).getTime() + 24 * 60 * 60 * 1000).toISOString()
}

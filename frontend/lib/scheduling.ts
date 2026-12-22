import { authService } from '@/lib/auth'
import type { InterviewStage } from '@/lib/selection-interview'

// 面接の日程調整（学生。SOCAIAGENT-923）。企業から届いたリンクで候補を見て、1つ選んで確定する。

export interface SchedulingSlot {
  id: number
  start_at: string
  end_at: string
}

export type StudentSchedulingStatus = 'open' | 'confirmed' | 'cancelled' | 'expired'

export interface StudentScheduling {
  company_name: string
  stage: InterviewStage
  duration_min: number
  status: StudentSchedulingStatus
  slots: SchedulingSlot[]
  confirmed_slot?: SchedulingSlot
}

/** 失敗の種類。画面の出し分けに使う。 */
export class SchedulingError extends Error {
  constructor(
    message: string,
    readonly status: number,
  ) {
    super(message)
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response
  try {
    res = await fetch(`/api/scheduling/${path}`, {
      ...init,
      headers: { ...authService.getUserFetchHeaders(), ...(init?.body ? { 'Content-Type': 'application/json' } : {}) },
      cache: 'no-store',
    })
  } catch {
    throw new SchedulingError('通信できませんでした。通信状態を確認して、もう一度お試しください。', 0)
  }
  if (!res.ok) {
    let message = '日程調整の処理に失敗しました。もう一度お試しください。'
    try {
      const body = (await res.json()) as { message?: string; error?: string }
      message = body.message ?? body.error ?? message
    } catch {
      // JSON でなければ既定の文面
    }
    throw new SchedulingError(message, res.status)
  }
  return (await res.json()) as T
}

export const schedulingService = {
  get(token: string): Promise<StudentScheduling> {
    return request<StudentScheduling>(encodeURIComponent(token))
  },
  confirm(token: string, slotId: number): Promise<StudentScheduling> {
    return request<StudentScheduling>(`${encodeURIComponent(token)}/confirm`, {
      method: 'POST',
      body: JSON.stringify({ slot_id: slotId }),
    })
  },
}

const dayFormatter = new Intl.DateTimeFormat('ja-JP', { month: 'numeric', day: 'numeric', weekday: 'short', timeZone: 'Asia/Tokyo' })
const timeFormatter = new Intl.DateTimeFormat('ja-JP', { hour: '2-digit', minute: '2-digit', timeZone: 'Asia/Tokyo' })

/** 「1/4（月）」の形。日本時間で表示する。 */
export function slotDay(iso: string): string {
  return dayFormatter.format(new Date(iso)).replace(/\((.)\)/, '（$1）')
}

/** 「09:00〜10:00」の形。 */
export function slotTimeRange(slot: SchedulingSlot): string {
  return `${timeFormatter.format(new Date(slot.start_at))}〜${timeFormatter.format(new Date(slot.end_at))}`
}

/** 候補を日ごとにまとめる（並びは受け取った順＝日時順）。 */
export function groupSlotsByDay(slots: SchedulingSlot[]): { day: string; slots: SchedulingSlot[] }[] {
  const out: { day: string; slots: SchedulingSlot[] }[] = []
  for (const s of slots) {
    const day = slotDay(s.start_at)
    const last = out[out.length - 1]
    if (last && last.day === day) last.slots.push(s)
    else out.push({ day, slots: [s] })
  }
  return out
}

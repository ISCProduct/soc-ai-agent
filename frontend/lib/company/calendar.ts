import { companyAuthService } from '@/lib/company/auth'
import { isGoogleAuthUrl } from '@/lib/google-auth-url'

// 面接官のカレンダー連携（SOCAIAGENT-923）。
//
// 連携はログイン中の面接官本人のもの。空き時間の参照と面接の予定の作成だけを許可してもらう。
// Outlook（Microsoft）は準備中で、Backend は available=false を返す。

export type CalendarProvider = 'google' | 'microsoft'

export interface CalendarConnection {
  provider: CalendarProvider
  available: boolean
  connected: boolean
  connected_at?: string
}

export const CALENDAR_PROVIDER_LABELS: Record<CalendarProvider, string> = {
  google: 'Google カレンダー',
  microsoft: 'Outlook カレンダー',
}

async function request(path: string, init?: RequestInit): Promise<Response> {
  const res = await fetch(`/api/company-portal/calendar${path}`, {
    ...init,
    headers: { ...companyAuthService.getAuthHeaders(), ...init?.headers },
  })
  if (!res.ok) {
    let message = 'カレンダー連携の処理に失敗しました'
    try {
      const body = (await res.json()) as { message?: string; error?: string }
      message = body.message ?? body.error ?? message
    } catch {
      // JSON でなければ既定の文面
    }
    throw new Error(message)
  }
  return res
}

export const companyCalendarService = {
  async list(): Promise<CalendarConnection[]> {
    const data = (await (await request('/connections')).json()) as { connections?: CalendarConnection[] }
    return data.connections ?? []
  },

  /** 同意画面の URL を受け取る。Google 以外の URL へは遷移させない。 */
  async startUrl(provider: CalendarProvider): Promise<string> {
    const data = (await (await request(`/oauth/${provider}/start`)).json()) as { auth_url?: unknown }
    if (!isGoogleAuthUrl(data.auth_url)) throw new Error('連携の開始に失敗しました')
    return data.auth_url
  },

  async disconnect(provider: CalendarProvider): Promise<void> {
    await request(`/connections/${provider}`, { method: 'DELETE' })
  },

  /** 連携の画面から戻ったときの完了コードを送る。連携を始めた本人のときだけ保存される。 */
  async complete(code: string): Promise<void> {
    await request('/oauth/complete', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ code }),
    })
  },
}

const CALLBACK_ERRORS: Record<string, string> = {
  denied: 'Google の画面で許可されなかったため、連携していません。',
  auth_failed: '連携の有効期限が切れたか、別の画面で始めた連携です。もう一度「連携する」から始めてください。',
  unavailable: 'カレンダー連携は現在利用できません。時間をおいてもう一度お試しください。',
}

/**
 * 連携のコールバックから戻ったときのクエリを読む。
 * calendar_complete は完了コード（送ると連携が保存される）、calendar_error は失敗の理由。
 */
export function calendarCallbackResult(
  params: URLSearchParams,
): { complete: string } | { severity: 'error'; message: string } | null {
  const complete = params.get('calendar_complete')
  if (complete) return { complete }
  const code = params.get('calendar_error')
  if (code === null) return null
  return {
    severity: 'error',
    message: CALLBACK_ERRORS[code] ?? 'Google カレンダーと連携できませんでした。もう一度お試しください。',
  }
}

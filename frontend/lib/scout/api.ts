import { authService } from '@/lib/auth'
import { UserFacingApiError } from '@/lib/user-facing-error'

export type ScoutStatus = 'sent' | 'viewed' | 'accepted' | 'declined'

export interface StudentScout {
  id: number
  company_id: number
  company_name: string
  /** 企業が添えた求人の名前。求人が今も公開中のときだけ入る（SOCAIAGENT-1045） */
  job_title?: string
  message: string
  status: ScoutStatus
  created_at: string
  /** この企業へメールアドレスを開示した日時。未開示は null（SOCAIAGENT-897） */
  contact_shared_at?: string | null
}

/** ブロック中の企業（SOCAIAGENT-1019）。企業名が取れない企業は name が空文字 */
export interface BlockedCompany {
  id: number
  name: string
}

export interface StudentScoutList {
  items: StudentScout[]
  total: number
  /** 互換のため残っている ID だけの一覧。画面は blocked_companies を使う */
  blocked_company_ids: number[]
  /** ブロック中の企業をブロックした順に（SOCAIAGENT-1019）。古いバックエンドでは返らない */
  blocked_companies?: BlockedCompany[]
  /** 承諾時にメール開示の同意欄を出すか */
  contact_share_enabled?: boolean
}

export interface AcceptScoutResult {
  id: number
  status: ScoutStatus
  contact_shared_at?: string | null
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/api/bff/user${path}`, {
    ...init,
    headers: {
      ...authService.getUserFetchHeaders(),
      ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
      ...init?.headers,
    },
  })
  if (!res.ok) {
    if (res.status === 404 || res.status === 422) {
      const body = await res.json().catch(() => null) as { message?: string; error?: string } | null
      const message = body?.message ?? body?.error
      // scout_controller.go と ScoutService が返す、学生に表示できる理由だけを通す。
      if (
        (res.status === 404 && message === 'スカウトが見つかりません') ||
        (res.status === 422 && (message === '辞退したスカウトは承諾できません' || message === '企業が指定されていません'))
      ) {
        throw new UserFacingApiError(message, res.status)
      }
    }
    throw new Error('リクエストに失敗しました')
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

export const studentScoutService = {
  list(params?: { limit?: number; offset?: number }): Promise<StudentScoutList> {
    const q = new URLSearchParams()
    if (params?.limit != null) q.set('limit', String(params.limit))
    if (params?.offset != null) q.set('offset', String(params.offset))
    const search = q.toString()
    return request(`/scouts${search ? `?${search}` : ''}`)
  },

  view(id: number): Promise<StudentScout & { company_id: number }> {
    return request(`/scouts/${id}/view`, { method: 'POST' })
  },

  /** shareEmail を渡すと、その企業にだけメールアドレスを開示する同意も送る（取り消せない） */
  accept(id: number, shareEmail?: boolean): Promise<AcceptScoutResult> {
    return request(`/scouts/${id}/accept`, {
      method: 'POST',
      ...(shareEmail === undefined ? {} : { body: JSON.stringify({ share_email: shareEmail }) }),
    })
  },

  decline(id: number): Promise<{ id: number; status: ScoutStatus }> {
    return request(`/scouts/${id}/decline`, { method: 'POST' })
  },

  blockCompany(companyId: number): Promise<void> {
    return request('/scout-blocks', {
      method: 'POST',
      body: JSON.stringify({ company_id: companyId }),
    })
  },
}

export const SCOUT_STATUS_LABEL: Record<ScoutStatus, string> = {
  sent: '未読',
  viewed: '既読',
  accepted: '承諾',
  declined: '辞退',
}

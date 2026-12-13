import { companyAuthService } from '@/lib/company/auth'
import type { InterviewStage, MeetingProvider, SelectionInterview, SelectionStage } from '@/lib/selection-interview'

// 企業ポータルのダッシュボードと応募者管理（#1320）。
//
// company_id はサーバー側がJWTから解決するため、クライアントからは送らない。
// 送っても無視される。

export interface CompanyDashboard {
  pending_applications: number
  published_jobs: number
  new_candidates: number
  new_candidate_window_days: number
  // 0件の段階は含まれない。未取得のときは空。
  status_counts?: Record<string, number>
}

export interface ApplicationListItem {
  id: number
  user_id: number
  // student_name はスカウト公開に同意した学生のみ入る。
  // 未同意なら空文字。#1319 で方針が決まるまでは既存の同意ルールに従う。
  student_name: string
  status: string
  notes: string
  applied_at?: string
  status_updated_at?: string
  created_at: string
  // 本選考の選考ステップ（SOCAIAGENT-911）。未設定の応募は screening。
  selection_stage?: SelectionStage
  // この応募に設定した面接の予定（日時順）。
  interviews?: SelectionInterview[]
  // 不採用の結果を学生に見せ始める日時（SOCAIAGENT-911）。不採用の応募にだけ付く。
  result_disclose_at?: string
}

export interface CreateInterviewInput {
  stage: InterviewStage
  // ISO 8601（タイムゾーン付き）
  scheduled_at: string
  meeting_provider: MeetingProvider
  meeting_url: string
}

export interface ApplicationListResult {
  applications: ApplicationListItem[]
  total: number
  limit: number
  offset: number
}

// 選考ステータスの表示名。値は Backend の ValidStatuses と揃えること
// （docs/requirements/application-status-transition.md）。
export const APPLICATION_STATUS_LABELS: Record<string, string> = {
  not_applied: '未応募',
  applied: '応募済み',
  document_screening: '書類選考中',
  document_passed: '書類通過',
  interview_scheduled: '面接予定',
  interview_in_progress: '面接中',
  offered: '内定',
  accepted: '内定承諾',
  withdrawn: '辞退',
  rejected: '不採用',
}

// 企業側が次の行動を取るべきステータス。
// Backend の PortalPendingStatuses と揃える。
export const PENDING_STATUSES = [
  'applied',
  'document_screening',
  'document_passed',
  'interview_scheduled',
  'interview_in_progress',
  'offered',
] as const

// 企業が実行できる遷移。Backend の adminAllowedTransitions のうち、
// 企業側の操作としてUIに出すもの。ここに無い遷移を送ると 409 が返る。
export const ALLOWED_TRANSITIONS: Record<string, string[]> = {
  applied: ['document_screening', 'rejected'],
  document_screening: ['document_passed', 'rejected'],
  document_passed: ['interview_scheduled', 'rejected'],
  interview_scheduled: ['interview_in_progress', 'rejected'],
  interview_in_progress: ['offered', 'rejected'],
  offered: [],
}

export function statusLabel(status: string): string {
  return APPLICATION_STATUS_LABELS[status] ?? status
}

async function errorMessageFrom(res: Response): Promise<string | null> {
  try {
    const body: unknown = await res.json()
    if (body && typeof body === 'object' && 'error' in body && typeof body.error === 'string') {
      return body.error
    }
  } catch {
    // 本文が JSON でなければ既定の文言を使う。
  }
  return null
}

async function request<T>(path: string, init?: RequestInit, conflictMessage?: string): Promise<T> {
  const res = await fetch(`/api/company-portal${path}`, {
    ...init,
    headers: {
      ...companyAuthService.getAuthHeaders(),
      ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
      ...init?.headers,
    },
  })
  if (!res.ok) {
    if (res.status === 403) {
      throw new Error('この操作を行う権限がありません。')
    }
    if (res.status === 409) {
      // 遷移表に無い変更。画面の選択肢が古い可能性がある。
      // 選考ステップ・面接はサーバーが理由（不正な遷移／選考終了／同時更新）を返すので、それを優先する。
      if (conflictMessage) throw new Error((await errorMessageFrom(res)) ?? conflictMessage)
      throw new Error('この選考ステータスへは変更できません。画面を再読み込みしてください。')
    }
    if (res.status === 422) {
      // 入力の誤り。サーバーの文言（日本語）をそのまま見せる。
      throw new Error((await errorMessageFrom(res)) ?? '入力内容を確認してください。')
    }
    throw new Error('リクエストに失敗しました')
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

export const companyApplicationService = {
  async fetchDashboard(): Promise<CompanyDashboard> {
    return request<CompanyDashboard>('/dashboard')
  },

  async list(params: { status?: string; limit?: number; offset?: number } = {}): Promise<ApplicationListResult> {
    const q = new URLSearchParams()
    if (params.status) q.set('status', params.status)
    if (params.limit !== undefined) q.set('limit', String(params.limit))
    if (params.offset !== undefined) q.set('offset', String(params.offset))
    const suffix = q.toString() ? `?${q.toString()}` : ''
    return request<ApplicationListResult>(`/applications${suffix}`)
  },

  // resultDiscloseAt は不採用の結果を学生に見せ始める日時（UTC の ISO 8601。SOCAIAGENT-911）。
  async updateStatus(
    applicationId: number,
    status: string,
    opts: { notes?: string; resultDiscloseAt?: string } = {},
  ): Promise<ApplicationListItem> {
    return request<ApplicationListItem>(`/applications/${applicationId}/status`, {
      method: 'PATCH',
      body: JSON.stringify({
        status,
        ...(opts.notes !== undefined ? { notes: opts.notes } : {}),
        ...(opts.resultDiscloseAt !== undefined ? { result_disclose_at: opts.resultDiscloseAt } : {}),
      }),
    })
  },

  // 選考ステップを1つ進める、または不合格にする（SOCAIAGENT-911）。owner のみ。
  // 不合格のときは resultDiscloseAt（公開日時）も送る。
  async updateStage(
    applicationId: number,
    selectionStage: SelectionStage,
    resultDiscloseAt?: string,
  ): Promise<ApplicationListItem> {
    return request<ApplicationListItem>(
      `/applications/${applicationId}/stage`,
      {
        method: 'PATCH',
        body: JSON.stringify({
          selection_stage: selectionStage,
          ...(resultDiscloseAt !== undefined ? { result_disclose_at: resultDiscloseAt } : {}),
        }),
      },
      'この選考ステップへは変更できません。画面を再読み込みしてください。',
    )
  },

  // 面接の予定と Zoom/Meet の面接リンクを設定する（SOCAIAGENT-911）。owner のみ。
  async createInterview(applicationId: number, input: CreateInterviewInput): Promise<SelectionInterview> {
    return request<SelectionInterview>(
      `/applications/${applicationId}/interviews`,
      { method: 'POST', body: JSON.stringify(input) },
      '選考が終わった応募には面接を設定できません。画面を再読み込みしてください。',
    )
  },
}

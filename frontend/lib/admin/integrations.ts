import { authService } from '@/lib/auth'
import { adminFetchJson } from '@/lib/admin/fetch'

/** 外部連携（API）の認証情報（SOCAIAGENT-857）。秘密の値は一覧には含まれない。 */
export type IntegrationClientKind = 'oauth' | 'api_key'

export type IntegrationClient = {
  id: number
  school_id: number
  name: string
  kind: IntegrationClientKind
  client_id: string
  scopes: string[]
  status: 'active' | 'revoked'
  revoked_at: string | null
  last_used_at: string | null
  created_at: string
}

export type IntegrationClientList = {
  clients: IntegrationClient[]
  /** 発行できる権限の一覧（表示順） */
  scopes: string[]
}

/** 発行の応答。秘密の値はこの応答でだけ返る（再表示できない）。 */
export type IssuedIntegrationClient = {
  client: IntegrationClient
  client_secret?: string
  api_key?: string
}

export type IssueIntegrationClientInput = {
  school_id: number
  name: string
  kind: IntegrationClientKind
  scopes: string[]
}

/** 権限の表示名。未知の権限はそのまま表示する。 */
export const INTEGRATION_SCOPE_LABELS: Record<string, string> = {
  'companies:read': '会社の照会',
  'exam_reports:read': '受験報告の確認',
  'exam_reports:write': '受験報告の送信',
  'selection_flows:write': '選考の流れの送信',
  'job_postings:write': '求人の送信',
}

export const INTEGRATION_KIND_LABELS: Record<IntegrationClientKind, string> = {
  oauth: 'OAuth（推奨）',
  api_key: 'API キー',
}

export function integrationScopeLabel(scope: string): string {
  return INTEGRATION_SCOPE_LABELS[scope] ?? scope
}

export async function listIntegrationClients(): Promise<IntegrationClientList> {
  return adminFetchJson<IntegrationClientList>(
    '/api/admin/integrations/clients',
    { headers: authService.getAdminFetchHeaders(), cache: 'no-store' },
    '外部連携の認証情報を読み込めませんでした',
  )
}

export async function issueIntegrationClient(input: IssueIntegrationClientInput): Promise<IssuedIntegrationClient> {
  return adminFetchJson<IssuedIntegrationClient>(
    '/api/admin/integrations/clients',
    {
      method: 'POST',
      headers: { ...authService.getAdminFetchHeaders(), 'Content-Type': 'application/json' },
      body: JSON.stringify(input),
      cache: 'no-store',
    },
    '認証情報を発行できませんでした',
  )
}

export async function revokeIntegrationClient(id: number): Promise<IntegrationClient> {
  const res = await adminFetchJson<{ client: IntegrationClient }>(
    `/api/admin/integrations/clients/${id}/revoke`,
    { method: 'POST', headers: authService.getAdminFetchHeaders() },
    '認証情報を停止できませんでした',
  )
  return res.client
}

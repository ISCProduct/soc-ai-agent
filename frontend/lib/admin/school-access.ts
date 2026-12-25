import { authService } from '@/lib/auth'
import { adminFetchJson, adminPermissionErrorOptions, toAdminErrorMessage } from '@/lib/admin/fetch'

const SCHOOL_ACCESS_ERROR = '学校アクセス情報の取得に失敗しました'
const SCHOOL_ACCESS_ERROR_OPTIONS = adminPermissionErrorOptions(
  SCHOOL_ACCESS_ERROR, '学校アクセス情報を確認する権限がありません。',
)

export interface AdminSchool {
  id: number
  organization_id: number
  name: string
  status: string
}

export interface AdminSchoolAccess {
  restricted: boolean
  schools: AdminSchool[]
}

/**
 * 入口のカードが数える範囲（SOCAIAGENT-1054）。
 * 学校ID / 'all' = システム管理者の全学校（school_id を付けない）/ 'none' = 担当校が無い / undefined = 学校の解決前（取得しない）。
 */
export type SchoolScope = number | 'all' | 'none' | undefined

/** SchoolScope を API の school_id クエリ（先頭の & 付き）にする。 */
export const schoolIdQuery = (scope: SchoolScope) => (typeof scope === 'number' ? `&school_id=${scope}` : '')

export type SchoolAccessResolution =
  | { ok: true; access: AdminSchoolAccess }
  | { ok: false; error: string }

// 管理者が学校フィルタUIで選べる学校一覧と、無制限(システム管理者)かどうかを取得する。
export async function getAdminSchoolAccess(): Promise<AdminSchoolAccess> {
  const access = await adminFetchJson<AdminSchoolAccess | undefined>('/api/admin/me/school-access', {
    headers: authService.getAdminFetchHeaders(),
  }, SCHOOL_ACCESS_ERROR)
  if (typeof access?.restricted !== 'boolean') throw new Error(SCHOOL_ACCESS_ERROR)
  return { ...access, schools: access.schools ?? [] }
}

export function toSchoolAccessErrorMessage(error: unknown): string {
  return toAdminErrorMessage(error, SCHOOL_ACCESS_ERROR_OPTIONS)
}

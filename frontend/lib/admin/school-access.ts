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

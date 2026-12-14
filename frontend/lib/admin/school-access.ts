import { authService } from '@/lib/auth'
import { assertAdminResponseOk, toAdminErrorMessage } from '@/lib/admin/fetch'

const SCHOOL_ACCESS_ERROR = '学校アクセス情報の取得に失敗しました'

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

// 管理者が学校フィルタUIで選べる学校一覧と、無制限(システム管理者)かどうかを取得する。
export async function getAdminSchoolAccess(): Promise<AdminSchoolAccess> {
  const res = await fetch('/api/admin/me/school-access', {
    headers: authService.getAdminFetchHeaders(),
  })
  await assertAdminResponseOk(res, SCHOOL_ACCESS_ERROR)
  const access: AdminSchoolAccess = await res.json()
  return { ...access, schools: access.schools ?? [] }
}

export function toSchoolAccessErrorMessage(error: unknown): string {
  return toAdminErrorMessage(error, {
    fallback: SCHOOL_ACCESS_ERROR,
    byStatus: { 403: '学校アクセス情報を確認する権限がありません。担当の管理者に確認してください。' },
  })
}

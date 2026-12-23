import { cookies, headers } from 'next/headers'
import { redirect } from 'next/navigation'
import { SERVER_BACKEND_URL } from '@/lib/auth/session-cookies'
import { AUTH_REFRESH_TIMEOUT_MS, fetchAndReadWithTimeout } from '@/lib/fetch-timeout'
import { extractTenantSlug } from '@/lib/tenant'
import type { User } from '@/lib/auth'
import { fixUserNameMojibake } from './user-name'
import { TERMS_RETURN_PATH_HEADER, termsConsentPath } from '@/lib/terms'
import { isTermsConsentRequired, TermsConsentRequiredError } from '@/lib/user-facing-error'

export interface SessionCredentials {
  userId: string
  userToken: string
}

// ponytail: E2Eのみ。e2e/fixtures/auth.ts の TEST_USER / TEST_ADMIN と user_id を揃える
const E2E_MOCK_USERS: Record<string, Pick<User, 'email' | 'name' | 'is_guest' | 'is_admin'>> = {
  '1': { email: 'test@example.com', name: 'テストユーザー', is_guest: false, is_admin: false },
  '99': { email: 'admin@example.com', name: '管理者', is_guest: false, is_admin: true },
}

function getE2eMockUser(creds: SessionCredentials): User | null {
  if (process.env.E2E_MOCK_AUTH !== 'true') return null
  const profile = E2E_MOCK_USERS[creds.userId]
  if (!profile) return null
  return { user_id: Number(creds.userId), ...profile }
}

function mapUser(data: Record<string, unknown>): User {
  const userId = data.user_id
  return {
    user_id: typeof userId === 'string' ? Number(userId) : (userId as number),
    email: String(data.email ?? ''),
    name: fixUserNameMojibake(String(data.name ?? '')),
    is_guest: Boolean(data.is_guest),
    target_level: typeof data.target_level === 'string' ? data.target_level : undefined,
    school_name: typeof data.school_name === 'string' ? data.school_name : undefined,
    is_admin: typeof data.is_admin === 'boolean' ? data.is_admin : undefined,
    is_staff: typeof data.is_staff === 'boolean' ? data.is_staff : undefined,
    certifications_acquired:
      typeof data.certifications_acquired === 'string' ? data.certifications_acquired : undefined,
    certifications_in_progress:
      typeof data.certifications_in_progress === 'string' ? data.certifications_in_progress : undefined,
    oauth_provider: typeof data.oauth_provider === 'string' ? data.oauth_provider : undefined,
    avatar_url: typeof data.avatar_url === 'string' ? data.avatar_url : undefined,
  }
}

export async function getSessionCredentials(): Promise<SessionCredentials | null> {
  const cookieStore = await cookies()
  const userId = cookieStore.get('user_id')?.value
  const userToken = cookieStore.get('user_token')?.value
  if (!userId || !userToken) return null
  return { userId, userToken }
}

export function buildUserAuthHeaders(
  creds: SessionCredentials,
  tenantSlug?: string,
): Record<string, string> {
  const authHeaders: Record<string, string> = {
    'X-User-ID': creds.userId,
    'X-User-Token': creds.userToken,
  }
  if (tenantSlug) authHeaders['X-Tenant-Slug'] = tenantSlug
  return authHeaders
}

export async function getServerUserAuthHeaders(): Promise<Record<string, string> | null> {
  const creds = await getSessionCredentials()
  if (!creds) return null
  const headerStore = await headers()
  const tenantSlug = extractTenantSlug(headerStore.get('host') ?? '')
  return buildUserAuthHeaders(creds, tenantSlug || undefined)
}

export async function getSessionUser(): Promise<User | null> {
  const creds = await getSessionCredentials()
  if (!creds) return null

  const e2eUser = getE2eMockUser(creds)
  if (e2eUser) return e2eUser

  const headerStore = await headers()
  const tenantSlug = extractTenantSlug(headerStore.get('host') ?? '')
  const authHeaders = buildUserAuthHeaders(creds, tenantSlug || undefined)
  if (!authHeaders['X-User-Token']) return null

  // Backend が落ちていると fetch は例外を投げる。これを Server Component の
  // 外へ出すと `requireSessionUser()` を呼ぶ全ページが 500 になり、画面には
  // digest 付きの `TypeError: fetch failed` しか出ない。未ログイン扱いにして
  // /login へ倒す。/login は同じ経路を通らないのでループしない。
  //
  // タイムアウトは本文の読み込みまで掛ける（#1476）。SSR はこの応答を待って
  // から描画するので、ヘッダーだけに掛けると res.json() が半開きで固まった
  // ときに画面が返らない。
  let data: Record<string, unknown> | null
  try {
    data = await fetchAndReadWithTimeout(
      `${SERVER_BACKEND_URL}/api/auth/user`,
      { headers: authHeaders, cache: 'no-store' },
      AUTH_REFRESH_TIMEOUT_MS,
      async (res) => {
        if (res.ok) return (await res.json()) as Record<string, unknown>
        if (res.status === 403 && isTermsConsentRequired(res.status, await res.json().catch(() => null))) {
          throw new TermsConsentRequiredError()
        }
        return null
      },
    )
  } catch (error) {
    if (error instanceof TermsConsentRequiredError) {
      redirect(termsConsentPath(headerStore.get(TERMS_RETURN_PATH_HEADER) ?? '/', 'student'))
    }
    return null
  }
  if (!data) return null
  return mapUser(data)
}

export async function requireSessionUser(): Promise<User> {
  const user = await getSessionUser()
  if (!user) redirect('/login')
  return user
}

export async function requireAdminUser(): Promise<User> {
  const user = await requireSessionUser()
  // 管理者に加えて職員（教員・キャリア担当）も管理エリアに入れる。
  if (!user.is_admin && !user.is_staff) redirect('/')
  return user
}

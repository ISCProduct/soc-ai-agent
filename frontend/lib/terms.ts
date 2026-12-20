export type TermsVersions = { terms_version: string; privacy_version: string }
export type TermsPortal = 'student' | 'company'

export class TermsVersionError extends Error {
  constructor() {
    super('最新版の利用規約とプライバシーポリシーを確認し、もう一度同意してください。')
  }
}

export class TermsConsentRequiredError extends Error {
  constructor() {
    super('最新版の利用規約とプライバシーポリシーへの同意が必要です。')
  }
}

// middleware の同意状態取得に失敗しても、保護 API の応答から同意画面へ誘導する。
export function redirectCompanyTermsConsent(error: unknown, replace: (href: string) => void): boolean {
  if (!(error instanceof TermsConsentRequiredError)) return false
  const returnPath = termsReturnPath(window.location.pathname + window.location.search, 'company')
  const params = new URLSearchParams({ portal: 'company', returnTo: returnPath })
  replace(`/terms/consent?${params}`)
  return true
}

export function termsAuthHeaders(headers: Headers, portal: TermsPortal): Headers {
  const result = new Headers()
  const tokenName = portal === 'company' ? 'X-Company-User-Token' : 'X-User-Token'
  const token = headers.get(tokenName)
  if (token) result.set(tokenName, token)
  const tenant = headers.get('X-Tenant-Slug')
  if (tenant) result.set('X-Tenant-Slug', tenant)
  return result
}

export function termsPagePortal(path: string): TermsPortal | null {
  const publicPaths = [
    '/api', '/terms', '/privacy', '/contact', '/login', '/register',
    '/auth', '/verify-registration', '/verify-email', '/forgot-password',
    '/reset-password', '/error', '/admin', '/company-entry', '/company-portal/sign-in',
    '/company-portal/register', '/company-portal/setup', '/company-portal/forgot-password',
    '/company-portal/reset-password',
  ]
  if (publicPaths.some((base) => path === base || path.startsWith(base + '/'))) return null
  return path === '/company-portal' || path.startsWith('/company-portal/') ? 'company' : 'student'
}

export function termsReturnPath(path: string | null, portal: TermsPortal) {
  // 想定外のホスト名や別ポータルに遷移せず、元の画面かポータルのトップに戻る。
  if (path) {
    const [pathname, query] = path.split('?')
    if (/^\/(?:[a-zA-Z0-9_-]+\/)*[a-zA-Z0-9_-]+$/.test(pathname) && termsPagePortal(pathname) === portal) {
      const input = new URLSearchParams(query)
      const knownKeys = pathname === '/correlation-diagram' ? ['company_id', 'diagram_type']
        : pathname === '/results' ? ['session_id'] : []
      const kept = new URLSearchParams()
      for (const key of knownKeys) {
        const value = input.get(key)
        if (value && /^[a-zA-Z0-9_-]{1,80}$/.test(value)) kept.set(key, value)
      }
      return kept.size ? `${pathname}?${kept}` : pathname
    }
  }
  return portal === 'company' ? '/company-portal' : '/'
}

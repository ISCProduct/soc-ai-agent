import { safeReturnPath, TermsConsentRequiredError } from '@/lib/user-facing-error'
export { TermsConsentRequiredError } from '@/lib/user-facing-error'

export type TermsVersions = { terms_version: string; privacy_version: string }
export type TermsPortal = 'student' | 'company'
export const TERMS_RETURN_PATH_HEADER = 'X-Terms-Return-Path'

export class TermsVersionError extends Error {
  constructor() {
    super('最新版の利用規約とプライバシーポリシーを確認し、もう一度同意してください。')
  }
}

// middleware の同意状態取得に失敗しても、保護 API の応答から同意画面へ誘導する。
export function redirectCompanyTermsConsent(error: unknown, replace: (href: string) => void): boolean {
  if (!(error instanceof TermsConsentRequiredError)) return false
  if (!error.redirectHandled) replace(termsConsentPath(window.location.pathname + window.location.search, 'company'))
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
  const safe = safeReturnPath(path)
  if (safe) {
    try {
      // 正規化・デコード後のパスでもポータルの境界を確認する。
      const origin = 'https://return.invalid'
      const url = new URL(safe, origin)
      const decoded = new URL(decodeURIComponent(url.pathname), origin)
      if (url.origin === origin && decoded.origin === origin &&
          termsPagePortal(url.pathname) === portal && termsPagePortal(decoded.pathname) === portal) return safe
    } catch {
      // 不正なパーセントエンコードはトップに戻す。
    }
  }
  return portal === 'company' ? '/company-portal' : '/'
}

export function termsConsentPath(path: string, portal: TermsPortal): string {
  return `/terms/consent?${new URLSearchParams({ portal, returnTo: termsReturnPath(path, portal) })}`
}

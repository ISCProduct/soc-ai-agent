import { createHash, randomBytes } from 'node:crypto'
import type { NextResponse } from 'next/server'
import { extractTenantSlug } from '@/lib/tenant'

// OAuth ログインを始めたブラウザだけが持つ値 (SOCAIAGENT-683)。
// httpOnly Cookie に入れ、Backend へはハッシュ（bind）だけを渡す。完了時に Backend が照合する。
export const OAUTH_VERIFIER_COOKIE = 'oauth_verifier'

// Backend の OAuth state と同じ10分。プロバイダの同意画面で待つ時間を含む。
export const OAUTH_VERIFIER_COOKIE_OPTIONS = {
  httpOnly: true,
  secure: process.env.NODE_ENV === 'production',
  // プロバイダ → Backend → /auth/callback の遷移をまたぐので strict にしない
  sameSite: 'lax' as const,
  path: '/',
  maxAge: 60 * 10,
}

export function createOAuthVerifier(): string {
  return randomBytes(32).toString('base64url')
}

// Backend の authsvc.OAuthBindHash と同じ: base64url(SHA-256(verifier))、パディングなし
export function oauthBindOf(verifier: string): string {
  return createHash('sha256').update(verifier).digest('base64url')
}

// ルートのホストで始めたログインを学園のサブドメインへ受け渡すための、verifier の写し (SOCAIAGENT-988)。
// oauth_verifier は host-only なので学園のサブドメインでは読めない。こちらは Domain=<ルートのホスト> で置き、
// 学園のサブドメインの交換で使う。本番の Cookie は staging（stg.<本番>）にも送られるので、oauth_verifier とは別名にする。
export const TENANT_HANDOFF_COOKIE = 'tenant_handoff_verifier'

// 学園でもルートでもないサブドメイン。ここで始めたログインは受け渡さない
const NON_ROOT_LABELS = new Set(['www', 'api', 'api-stg', 'admin'])

/**
 * 受け渡しの Cookie の Domain。ルートのホスト（学園の slug が無い本番・staging のドメイン）のときだけ返す。
 * 学園のサブドメイン・localhost・IP など親ドメインが取れないときは undefined（従来どおり学園で再ログイン）。
 */
export function tenantHandoffCookieDomain(host: string): string | undefined {
  const hostname = host.split(':')[0].toLowerCase()
  const labels = hostname.split('.')
  if (labels.length < 2 || hostname.endsWith('.localhost') || /^[\d.]+$/.test(hostname)) return undefined
  if (extractTenantSlug(hostname) || NON_ROOT_LABELS.has(labels[0])) return undefined
  return hostname
}

export function tenantHandoffCookieOptions(domain: string) {
  return { ...OAUTH_VERIFIER_COOKIE_OPTIONS, domain }
}

/** 受け渡しの Cookie を消す。置いたときと同じ Domain（今のホストから学園の slug を除いたもの）で消す。 */
export function clearTenantHandoffCookie(response: NextResponse, host: string): void {
  const hostname = host.split(':')[0].toLowerCase()
  const slug = extractTenantSlug(hostname)
  const domain = tenantHandoffCookieDomain(slug ? hostname.slice(slug.length + 1) : hostname)
  if (!domain) return
  response.cookies.set(TENANT_HANDOFF_COOKIE, '', { ...tenantHandoffCookieOptions(domain), maxAge: 0 })
}

/** リクエストのホスト（Route Handler 用）。 */
export function requestHost(request: { headers: Headers; nextUrl: { host: string } }): string {
  return request.headers.get('host') ?? request.nextUrl.host
}

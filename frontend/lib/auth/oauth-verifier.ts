import { createHash, randomBytes } from 'node:crypto'
import type { NextResponse } from 'next/server'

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

// 受け渡しの Cookie を置いてよいルートのホスト。ホスト名からは推測せず、ビルド時の環境（NEXT_PUBLIC_APP_ENV）で決める。
// それ以外の環境（ローカル・テストなど）では置かない（従来どおり学園で再ログイン）。
const HANDOFF_ROOT_HOSTS: Record<string, string> = {
  production: 'shukatsu-ai.jp',
  staging: 'stg.shukatsu-ai.jp',
}

function handoffRootHost(): string | undefined {
  return HANDOFF_ROOT_HOSTS[process.env.NEXT_PUBLIC_APP_ENV ?? '']
}

function hostnameOf(host: string): string {
  return host.split(':')[0].toLowerCase()
}

/**
 * 受け渡しの Cookie の Domain。今のホストが、この環境のルートのホストと一致するときだけ返す。
 * 学園のサブドメイン・www・localhost など、一致しなければ undefined（Cookie を置かない）。
 */
export function tenantHandoffCookieDomain(host: string): string | undefined {
  const root = handoffRootHost()
  return root && hostnameOf(host) === root ? root : undefined
}

export function tenantHandoffCookieOptions(domain: string) {
  return { ...OAUTH_VERIFIER_COOKIE_OPTIONS, domain }
}

/** 受け渡しの Cookie を消す。今のホストがルートのホストかその学園のサブドメインなら、置いたときと同じ Domain で消す。 */
export function clearTenantHandoffCookie(response: NextResponse, host: string): void {
  const root = handoffRootHost()
  const hostname = hostnameOf(host)
  if (!root || (hostname !== root && !hostname.endsWith(`.${root}`))) return
  response.cookies.set(TENANT_HANDOFF_COOKIE, '', { ...tenantHandoffCookieOptions(root), maxAge: 0 })
}

/** 生の Cookie ヘッダーにある受け渡しの Cookie の数。同名の Cookie を差し込まれていないかを見る（cookies.get は1つしか返さない）。 */
export function countTenantHandoffCookies(cookieHeader: string | null): number {
  if (!cookieHeader) return 0
  return cookieHeader.split(';').filter((part) => part.split('=')[0].trim() === TENANT_HANDOFF_COOKIE).length
}

/** リクエストのホスト（Route Handler 用）。 */
export function requestHost(request: { headers: Headers; nextUrl: { host: string } }): string {
  return request.headers.get('host') ?? request.nextUrl.host
}

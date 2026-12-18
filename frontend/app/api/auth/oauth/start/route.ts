import { NextRequest, NextResponse } from 'next/server'
import { BACKEND_URL } from '@/lib/backend-url'
import {
  OAUTH_VERIFIER_COOKIE,
  OAUTH_VERIFIER_COOKIE_OPTIONS,
  TENANT_HANDOFF_COOKIE,
  createOAuthVerifier,
  oauthBindOf,
  requestHost,
  tenantHandoffCookieDomain,
  tenantHandoffCookieOptions,
} from '@/lib/auth/oauth-verifier'

const PROVIDERS = new Set(['google', 'github'])

// OAuth ログインの開始 (SOCAIAGENT-683)。verifier を httpOnly Cookie に入れ、
// そのハッシュ（bind）を付けて Backend の OAuth 開始へ送る。
// GET /api/auth/oauth/start?provider=google&tenant=<slug>
export async function GET(request: NextRequest) {
  const params = request.nextUrl.searchParams
  const provider = params.get('provider') ?? ''
  if (!PROVIDERS.has(provider)) {
    return NextResponse.json({ error: 'unknown provider' }, { status: 400 })
  }

  const verifier = createOAuthVerifier()
  const target = new URL(`${BACKEND_URL}/api/auth/${provider}`)
  const tenant = params.get('tenant')
  if (tenant) target.searchParams.set('tenant', tenant)
  target.searchParams.set('bind', oauthBindOf(verifier))
  // ルートのホストなら、学園のサブドメインでも読める写しを置き、Backend に受け渡してよいと伝える (SOCAIAGENT-988)
  const handoffDomain = tenant ? undefined : tenantHandoffCookieDomain(requestHost(request))
  if (handoffDomain) target.searchParams.set('handoff', '1')

  const response = NextResponse.redirect(target, 307)
  response.cookies.set(OAUTH_VERIFIER_COOKIE, verifier, OAUTH_VERIFIER_COOKIE_OPTIONS)
  if (handoffDomain) {
    response.cookies.set(TENANT_HANDOFF_COOKIE, verifier, tenantHandoffCookieOptions(handoffDomain))
  }
  return response
}

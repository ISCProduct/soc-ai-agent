import { NextRequest, NextResponse } from 'next/server'
import { BACKEND_URL } from '@/lib/backend-url'
import {
  OAUTH_VERIFIER_COOKIE,
  OAUTH_VERIFIER_COOKIE_OPTIONS,
  createOAuthVerifier,
  oauthBindOf,
} from '@/lib/auth/oauth-verifier'

const PROVIDERS = new Set(['google', 'github', 'saml', 'microsoft'])

// 学校の ID は数字だけ（Backend の経路にそのまま入れるため）
const SCHOOL_ID = /^[1-9][0-9]{0,9}$/

// Microsoft のログインに渡すアドレス。形の確認だけで、学園かどうかは Backend が確かめる（SOCAIAGENT-985）
const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
const MAX_EMAIL_LENGTH = 254

// OAuth ログインの開始 (SOCAIAGENT-683)。verifier を httpOnly Cookie に入れ、
// そのハッシュ（bind）を付けて Backend の OAuth 開始へ送る。
// GET /api/auth/oauth/start?provider=google&tenant=<slug>
// 学校の SAML ログインは provider=saml&school=<学校のID>（テストログインは &test=1）(SOCAIAGENT-858)
// 学校の Microsoft のログインは provider=microsoft&email=<学校のメールアドレス>（SOCAIAGENT-985）
export async function GET(request: NextRequest) {
  const params = request.nextUrl.searchParams
  const provider = params.get('provider') ?? ''
  if (!PROVIDERS.has(provider)) {
    return NextResponse.json({ error: 'unknown provider' }, { status: 400 })
  }
  const school = params.get('school') ?? ''
  if (provider === 'saml' && !SCHOOL_ID.test(school)) {
    return NextResponse.json({ error: 'invalid school' }, { status: 400 })
  }
  const email = (params.get('email') ?? '').trim()
  if (provider === 'microsoft' && (email.length > MAX_EMAIL_LENGTH || !EMAIL.test(email))) {
    return NextResponse.json({ error: 'invalid email' }, { status: 400 })
  }

  const verifier = createOAuthVerifier()
  const target = new URL(
    provider === 'saml' ? `${BACKEND_URL}/api/auth/saml/${school}/login` : `${BACKEND_URL}/api/auth/${provider}`
  )
  const tenant = params.get('tenant')
  if (tenant) target.searchParams.set('tenant', tenant)
  if (provider === 'saml' && params.get('test') === '1') target.searchParams.set('test', '1')
  if (provider === 'microsoft') target.searchParams.set('email', email)
  target.searchParams.set('bind', oauthBindOf(verifier))

  const response = NextResponse.redirect(target, 307)
  response.cookies.set(OAUTH_VERIFIER_COOKIE, verifier, OAUTH_VERIFIER_COOKIE_OPTIONS)
  return response
}

import { createHash } from 'node:crypto'
import { NextRequest } from 'next/server'
import { GET as START } from '@/app/api/auth/oauth/start/route'
import { POST as EXCHANGE } from '@/app/api/auth/oauth/exchange/route'
import { POST as BFF } from '@/app/api/bff/[...path]/route'
import { tenantHandoffCookieDomain } from '@/lib/auth/oauth-verifier'

// SOCAIAGENT-988: ルートのホストで始めたログインを、学園のサブドメインでログインした状態にする。
// verifier の写しを親ドメインの Cookie（tenant_handoff_verifier）に置き、学園の交換で使って消す。

const ROOT = 'https://shukatsu-ai.jp'
const TENANT = 'https://iwasaki.shukatsu-ai.jp'
const bindOf = (v: string) => createHash('sha256').update(v).digest('base64url')

function handoffCookie(setCookie: string): string | undefined {
  return setCookie.split(/,(?=\s*\w+=)/).find((c) => c.trim().startsWith('tenant_handoff_verifier='))
}
function cookieValue(cookie: string | undefined): string {
  return cookie?.match(/tenant_handoff_verifier=([^;]*)/)?.[1] ?? ''
}

// ルートのホストはホスト名から推測せず、環境（NEXT_PUBLIC_APP_ENV）で決めた値だけを許す
const originalEnv = process.env.NEXT_PUBLIC_APP_ENV
beforeEach(() => {
  process.env.NEXT_PUBLIC_APP_ENV = 'production'
})
afterAll(() => {
  process.env.NEXT_PUBLIC_APP_ENV = originalEnv
})

describe('tenantHandoffCookieDomain', () => {
  it.each([
    ['production', 'shukatsu-ai.jp', 'shukatsu-ai.jp'],
    ['production', 'shukatsu-ai.jp:443', 'shukatsu-ai.jp'],
    ['production', 'stg.shukatsu-ai.jp', undefined],
    ['production', 'iwasaki.shukatsu-ai.jp', undefined],
    ['production', 'www.shukatsu-ai.jp', undefined],
    ['production', 'evil-shukatsu-ai.jp', undefined],
    ['production', 'example.com', undefined],
    ['staging', 'stg.shukatsu-ai.jp', 'stg.shukatsu-ai.jp'],
    ['staging', 'shukatsu-ai.jp', undefined],
    ['staging', 'iwasaki.stg.shukatsu-ai.jp', undefined],
    ['', 'shukatsu-ai.jp', undefined],
    ['development', 'localhost:3000', undefined],
  ])('環境 %s・ホスト %s → %s', (env, host, want) => {
    process.env.NEXT_PUBLIC_APP_ENV = env
    expect(tenantHandoffCookieDomain(host)).toBe(want)
  })
})

describe('GET /api/auth/oauth/start の受け渡し', () => {
  it('ルートのホストでは同じ verifier を Domain 付きの Cookie にも置き、Backend に handoff=1 を渡す', async () => {
    const response = await START(new NextRequest(`${ROOT}/api/auth/oauth/start?provider=google`))
    const setCookie = response.headers.get('set-cookie') ?? ''
    const cookie = handoffCookie(setCookie) ?? ''
    expect(cookie).toMatch(/Domain=shukatsu-ai\.jp/i)
    expect(cookie).toMatch(/HttpOnly/i)
    expect(cookie).toMatch(/SameSite=lax/i)
    expect(cookie).toMatch(/Path=\//)
    expect(cookie).toMatch(/Max-Age=600/)
    const verifier = setCookie.match(/oauth_verifier=([^;]*)/)?.[1]
    expect(cookieValue(cookie)).toBe(verifier)
    const location = new URL(response.headers.get('location') ?? '')
    expect(location.searchParams.get('handoff')).toBe('1')
    expect(location.searchParams.get('bind')).toBe(bindOf(cookieValue(cookie)))
    expect(location.toString()).not.toContain(cookieValue(cookie))
  })

  it('環境のルートのホストと一致しなければ（staging の設定で本番のホスト）置かない', async () => {
    process.env.NEXT_PUBLIC_APP_ENV = 'staging'
    const response = await START(new NextRequest(`${ROOT}/api/auth/oauth/start?provider=google`))
    expect(handoffCookie(response.headers.get('set-cookie') ?? '')).toBeUndefined()
    expect(new URL(response.headers.get('location') ?? '').searchParams.has('handoff')).toBe(false)
  })

  it.each([
    ['学園のサブドメイン', `${TENANT}/api/auth/oauth/start?provider=google&tenant=iwasaki`],
    ['localhost', 'http://localhost:3000/api/auth/oauth/start?provider=google'],
  ])('%s では置かず、handoff も渡さない', async (_name, url) => {
    const response = await START(new NextRequest(url))
    expect(handoffCookie(response.headers.get('set-cookie') ?? '')).toBeUndefined()
    expect(new URL(response.headers.get('location') ?? '').searchParams.has('handoff')).toBe(false)
  })
})

describe('POST /api/bff/auth/login の受け渡し', () => {
  let fetchMock: jest.Mock
  let warn: jest.SpyInstance
  beforeEach(() => {
    warn = jest.spyOn(console, 'warn').mockImplementation(() => {})
    fetchMock = jest.fn()
    global.fetch = fetchMock
  })
  afterEach(() => warn.mockRestore())

  function login(base: string) {
    return BFF(
      new NextRequest(`${base}/api/bff/auth/login`, {
        method: 'POST',
        headers: { 'content-type': 'application/json', origin: base },
        body: JSON.stringify({ email: 'a@example.com', password: 'x' }),
      }),
      { params: Promise.resolve({ path: ['auth', 'login'] }) }
    )
  }
  const redirect = { error: 'tenant_redirect', redirect_url: `${TENANT}/auth/callback?provider=password&code=c` }

  it('ルートのホストでは handoff_bind を Backend に渡し、409 なら verifier を Domain 付きの Cookie に置く', async () => {
    fetchMock.mockResolvedValue(Response.json(redirect, { status: 409 }))
    const response = await login(ROOT)
    const sent = JSON.parse(fetchMock.mock.calls[0][1].body)
    expect(sent.email).toBe('a@example.com')
    const cookie = handoffCookie(response.headers.get('set-cookie') ?? '') ?? ''
    expect(cookie).toMatch(/Domain=shukatsu-ai\.jp/i)
    expect(cookie).toMatch(/HttpOnly/i)
    expect(sent.handoff_bind).toBe(bindOf(cookieValue(cookie)))
    expect(response.status).toBe(409)
    expect(await response.json()).toEqual(redirect)
  })

  it('環境のルートのホストと一致しなければ（設定なし）、ルートでも handoff_bind を付けず Cookie も置かない', async () => {
    process.env.NEXT_PUBLIC_APP_ENV = ''
    fetchMock.mockResolvedValue(Response.json(redirect, { status: 409 }))
    const response = await login(ROOT)
    expect(JSON.parse(new TextDecoder().decode(fetchMock.mock.calls[0][1].body))).not.toHaveProperty('handoff_bind')
    expect(handoffCookie(response.headers.get('set-cookie') ?? '')).toBeUndefined()
  })

  it('ルートでも 409 でなければ Cookie は置かない（セッションも出さない応答はそのまま）', async () => {
    fetchMock.mockResolvedValue(Response.json({ error: 'email_not_verified' }, { status: 403 }))
    const response = await login(ROOT)
    expect(handoffCookie(response.headers.get('set-cookie') ?? '')).toBeUndefined()
  })

  it('学園のサブドメインでは handoff_bind を付けず、Cookie も置かない', async () => {
    fetchMock.mockResolvedValue(Response.json(redirect, { status: 409 }))
    const response = await login(TENANT)
    // 学園のホストでは本文を読み替えず、そのまま中継する
    expect(JSON.parse(new TextDecoder().decode(fetchMock.mock.calls[0][1].body))).not.toHaveProperty('handoff_bind')
    expect(handoffCookie(response.headers.get('set-cookie') ?? '')).toBeUndefined()
  })
})

describe('POST /api/auth/oauth/exchange の受け渡し', () => {
  const backendAuth = { user_id: 7, email: 'a@example.com', name: '学生', user_token: 'user-jwt', refresh_token: 'refresh' }
  let fetchMock: jest.Mock
  let warn: jest.SpyInstance
  beforeEach(() => {
    fetchMock = jest.fn()
    global.fetch = fetchMock
    warn = jest.spyOn(console, 'warn').mockImplementation(() => {})
  })
  afterEach(() => warn.mockRestore())

  function exchange(cookie: string, body: Record<string, unknown> = { code: 'short-code' }, base = TENANT) {
    return EXCHANGE(
      new NextRequest(`${base}/api/auth/oauth/exchange`, {
        method: 'POST',
        headers: { 'content-type': 'application/json', origin: base, cookie },
        body: JSON.stringify(body),
      })
    )
  }
  const sentBody = () => JSON.parse(fetchMock.mock.calls[0][1].body)

  it('写ししか無ければ写しで交換し、交換後に同じ Domain で消す', async () => {
    fetchMock.mockResolvedValue({ ok: true, status: 200, json: async () => backendAuth })
    const response = await exchange('tenant_handoff_verifier=root-verifier')
    expect(response.status).toBe(200)
    expect(sentBody()).toEqual({ code: 'short-code', verifier: 'root-verifier', verifiers: [] })
    const setCookie = response.headers.get('set-cookie') ?? ''
    expect(setCookie).toContain('user_token=user-jwt')
    const cleared = handoffCookie(setCookie) ?? ''
    expect(cookieValue(cleared)).toBe('')
    expect(cleared).toMatch(/Domain=shukatsu-ai\.jp/i)
    expect(cleared).toMatch(/Path=\//)
    expect(cleared).toMatch(/Max-Age=0|Expires=Thu, 01 Jan 1970/i)
  })

  it('両方の verifier があれば両方を Backend に渡す（どちらが合うかは Backend が照合する）', async () => {
    fetchMock.mockResolvedValue({ ok: true, status: 200, json: async () => backendAuth })
    await exchange('oauth_verifier=host-verifier; tenant_handoff_verifier=root-verifier')
    expect(sentBody()).toEqual({ code: 'short-code', verifier: 'root-verifier', verifiers: ['host-verifier'] })
  })

  it('URL の印（handoff）があっても無くても、渡す verifier は変わらない', async () => {
    fetchMock.mockResolvedValue({ ok: true, status: 200, json: async () => backendAuth })
    await exchange('oauth_verifier=host-verifier', { code: 'short-code', handoff: true })
    expect(sentBody()).toEqual({ code: 'short-code', verifier: 'host-verifier', verifiers: [] })
  })

  it('verifier が1つも無ければ Backend に問い合わせない', async () => {
    const response = await exchange('')
    expect(response.status).toBe(400)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('印が無くても、同名の写しが2つあれば拒否する', async () => {
    const response = await exchange('tenant_handoff_verifier=a; tenant_handoff_verifier=b', { code: 'short-code' })
    expect(response.status).toBe(400)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('同名の写しが2つあれば拒否し、Backend に問い合わせず写しを消す', async () => {
    const response = await exchange('tenant_handoff_verifier=planted; oauth_verifier=x; tenant_handoff_verifier=root-verifier')
    expect(response.status).toBe(400)
    expect(fetchMock).not.toHaveBeenCalled()
    const setCookie = response.headers.get('set-cookie') ?? ''
    expect(setCookie).not.toContain('user_token=')
    const cleared = handoffCookie(setCookie) ?? ''
    expect(cookieValue(cleared)).toBe('')
    expect(cleared).toMatch(/Domain=shukatsu-ai\.jp/i)
  })

  it('Backend が拒否（verifier が合わない）しても写しを消し、セッションは張らない', async () => {
    fetchMock.mockResolvedValue({ ok: false, status: 400, json: async () => ({ error: 'invalid' }) })
    const response = await exchange('tenant_handoff_verifier=wrong')
    expect(response.status).toBe(400)
    const setCookie = response.headers.get('set-cookie') ?? ''
    expect(setCookie).not.toContain('user_token=')
    expect(cookieValue(handoffCookie(setCookie))).toBe('')
  })

  it('ルートのホストと関係ないホストでは、消すための Domain 付き Cookie も出さない', async () => {
    fetchMock.mockResolvedValue({ ok: false, status: 400, json: async () => ({ error: 'invalid' }) })
    const response = await exchange('tenant_handoff_verifier=x', { code: 'short-code' }, 'https://example.com')
    expect(handoffCookie(response.headers.get('set-cookie') ?? '')).toBeUndefined()
  })
})

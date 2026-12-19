import { NextRequest } from 'next/server'
import { POST as login } from '@/app/api/company-auth/login/route'
import { GET as me } from '@/app/api/company-auth/me/route'
import { POST as forgotPassword } from '@/app/api/company-auth/forgot-password/route'
import { POST as resetPassword } from '@/app/api/company-auth/reset-password/route'
import { POST as acceptInvite } from '@/app/api/company-auth/accept-invite/route'

const post = (path: string, body = '{"a":1}') =>
  new NextRequest(`http://localhost:3000/api/company-auth/${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', origin: 'http://localhost:3000' },
    body,
  })
const meReq = () =>
  new NextRequest('http://localhost:3000/api/company-auth/me', {
    headers: { 'x-company-user-id': '7', 'x-company-user-token': 'tok' },
  })

const cases: [string, () => Promise<Response>, string][] = [
  ['login', () => login(post('login')), 'login'],
  ['me', () => me(meReq()), 'me'],
  ['forgot-password', () => forgotPassword(post('forgot-password')), 'forgot-password'],
  ['reset-password', () => resetPassword(post('reset-password')), 'reset-password'],
  ['accept-invite', () => acceptInvite(post('accept-invite')), 'accept-invite'],
]

afterEach(() => jest.restoreAllMocks())

describe.each(cases)('company-auth/%s', (_n, call, path) => {
  it('Backend 不達で 503 + SERVICE_UNAVAILABLE を返し、接続先の詳細は出さない', async () => {
    jest.spyOn(global, 'fetch').mockRejectedValue(new Error('connect ECONNREFUSED 10.0.0.5:8080'))
    const res = await call()
    expect(res.status).toBe(503)
    const body = await res.json()
    expect(body.code).toBe('SERVICE_UNAVAILABLE')
    expect(typeof body.error).toBe('string')
    expect(body).not.toHaveProperty('detail')
    expect(JSON.stringify(body)).not.toContain('10.0.0.5')
  })

  it('正常系: 転送先・本文をそのまま渡し、Backend の応答をそのまま返す', async () => {
    const fetchMock = jest
      .spyOn(global, 'fetch')
      .mockResolvedValue(new Response('{"message":"ok"}', { status: 200, headers: { 'Content-Type': 'application/json' } }))
    const res = await call()
    const [url, init] = fetchMock.mock.calls[0]
    expect(String(url)).toMatch(new RegExp(`/api/company-auth/${path}$`))
    if (path === 'me') {
      expect(init?.headers).toMatchObject({ 'X-Company-User-ID': '7', 'X-Company-User-Token': 'tok' })
    } else {
      expect(init?.method).toBe('POST')
      expect(init?.body).toBe('{"a":1}')
    }
    expect(res.status).toBe(200)
  })
})

describe('company-auth/me の成功応答', () => {
  it('Backend が token を返しても画面へは渡さない', async () => {
    jest.spyOn(global, 'fetch').mockResolvedValue(
      new Response(
        JSON.stringify({
          company_user_id: 7,
          company_id: 1,
          email: 'hr@example.com',
          name: '担当',
          role: 'owner',
          token: 'company-jwt',
          refresh_token: 'company-refresh',
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    const res = await me(meReq())
    const body = (await res.json()) as Record<string, unknown>
    expect(res.status).toBe(200)
    expect(body).toMatchObject({
      company_user_id: 7,
      company_id: 1,
      email: 'hr@example.com',
      name: '担当',
      role: 'owner',
    })
    expect(body).not.toHaveProperty('token')
    expect(body).not.toHaveProperty('refresh_token')
    expect(JSON.stringify(body)).not.toContain('company-jwt')
    expect(JSON.stringify(body)).not.toContain('company-refresh')
  })
})

describe('Cookie 発行の流れ', () => {
  it.each([
    ['login', () => login(post('login'))],
    ['reset-password', () => resetPassword(post('reset-password'))],
    ['accept-invite', () => acceptInvite(post('accept-invite'))],
  ])('%s は成功時に Cookie を張りトークンを本文へ出さない', async (_n, call) => {
    jest.spyOn(global, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ company_user_id: 1, token: 'jwt', refresh_token: 'r' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    const res = await call()
    expect(res.headers.get('set-cookie')).toContain('company_user_token=')
    const body = await res.json()
    expect(body).not.toHaveProperty('token')
    expect(body.company_user_id).toBe(1)
  })
})

import { withTermsConsentRedirect } from '@/lib/terms-fetch'
import { TermsConsentRequiredError, termsReturnPath } from '@/lib/terms'
import { TERMS_CONSENT_REQUIRED_MESSAGE, userFacingApiMessage } from '@/lib/user-facing-error'
import { buildProxyJsonResponse } from '@/lib/api-proxy'
import { GET as getWeightScores } from '@/app/api/user/weight-scores/route'
import { NextRequest } from 'next/server'

const required = () => Response.json({ code: 'TERMS_CONSENT_REQUIRED', error: '最新の規約に同意してください' }, { status: 403 })

describe('規約未同意の API 応答', () => {
  it.each([
    ['/interview?company_id=42&company_name=Test', '/api/chat', 'student'],
    ['/company-portal/students?query=example', '/api/company-portal/students', 'company'],
    ['/company-portal/scouts', '/api/company-portal/scouts', 'company'],
    ['/company-portal/scout-templates', '/api/company-portal/scout-templates', 'company'],
  ])('%s の API エラーから同意画面へ遷移する', async (path, api, portal) => {
    const location = { href: `https://example.test${path}`, replace: jest.fn() }
    const fetcher = jest.fn().mockImplementation(async () => required())
    const wrapped = withTermsConsentRedirect(fetcher, location)
    await expect(wrapped(api)).rejects.toBeInstanceOf(TermsConsentRequiredError)
    await expect(wrapped(api)).rejects.toBeInstanceOf(TermsConsentRequiredError)
    expect(location.replace).toHaveBeenCalledTimes(1)
    const url = new URL(location.replace.mock.calls[0][0], location.href)
    expect(url.pathname).toBe('/terms/consent')
    expect(url.searchParams.get('portal')).toBe(portal)
    expect(url.searchParams.get('returnTo')).toBe(path)
  })

  it.each([401, 403, 503])('通常の %s は従来の処理に返す', async (status) => {
    const response = Response.json({ code: 'FORBIDDEN' }, { status })
    const location = { href: 'https://example.test/chat', replace: jest.fn() }
    const wrapped = withTermsConsentRedirect(jest.fn().mockResolvedValue(response), location)
    expect(await wrapped('/api/chat')).toBe(response)
    expect(await response.json()).toEqual({ code: 'FORBIDDEN' })
    expect(location.replace).not.toHaveBeenCalled()
  })

  it('別ポータルと別オリジンの応答で移動しない', async () => {
    const location = { href: 'https://example.test/company-portal/students', replace: jest.fn() }
    const wrapped = withTermsConsentRedirect(jest.fn().mockImplementation(async () => required()), location)
    expect((await wrapped('/api/chat')).status).toBe(403)
    expect((await wrapped('https://other.test/api/company-portal/students')).status).toBe(403)
    expect(location.replace).not.toHaveBeenCalled()
  })

  it('画面移動後の遅い応答で新しい画面を上書きしない', async () => {
    const location = { href: 'https://example.test/chat', replace: jest.fn() }
    const wrapped = withTermsConsentRedirect(jest.fn().mockImplementation(async () => {
      location.href = 'https://example.test/contact'
      return required()
    }), location)
    await expect(wrapped('/api/chat')).rejects.toMatchObject({ redirectHandled: true })
    expect(location.replace).not.toHaveBeenCalled()
  })

  it('学生の BFF が規約エラーコードを保持し、専用の文言を返す', async () => {
    const response = await buildProxyJsonResponse(required())
    const raw = await response.text()
    expect(JSON.parse(raw)).toMatchObject({ code: 'TERMS_CONSENT_REQUIRED', error: TERMS_CONSENT_REQUIRED_MESSAGE })
    expect(userFacingApiMessage(response.status, raw)).toBe(TERMS_CONSENT_REQUIRED_MESSAGE)
  })

  it('スコア取得の BFF も規約未同意を空配列の成功に変換しない', async () => {
    const originalFetch = global.fetch
    try {
      global.fetch = jest.fn().mockResolvedValue(required())
      const response = await getWeightScores(new NextRequest('https://example.test/api/user/weight-scores'))
      expect(response.status).toBe(403)
      expect(await response.json()).toMatchObject({ code: 'TERMS_CONSENT_REQUIRED' })
    } finally {
      global.fetch = originalFetch
    }
  })
})

describe('再同意後の戻り先', () => {
  it.each([
    '/interview?company_name=%E4%BC%81%E6%A5%AD&company_id=42',
    '/es-rewrite?company_name=A%26B',
    '/profile?calendar_connected=1',
    '/?tab=1',
    '/results?session_id=42&filter=x',
  ])('学生のクエリを保持する: %s', (path) => {
    expect(termsReturnPath(path, 'student')).toBe(path)
  })

  it.each(['//evil.example', '/\\evil.example', '/company-portal/students', '/terms/consent', '/error', '/profile/../company-portal', '/%63ompany-portal', '/%5cevil.example'])('学生の不正な戻り先 %s を拒否する', (path) => {
    expect(termsReturnPath(path, 'student')).toBe('/')
  })

  it('企業のクエリを保持し別ポータルを拒否する', () => {
    expect(termsReturnPath('/company-portal/students?query=a&query=b', 'company')).toBe('/company-portal/students?query=a&query=b')
    expect(termsReturnPath('/profile?calendar_connected=1', 'company')).toBe('/company-portal')
    expect(termsReturnPath('/company-portal/../profile', 'company')).toBe('/company-portal')
  })
})

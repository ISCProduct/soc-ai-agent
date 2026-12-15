/**
 * @jest-environment jsdom
 */
import { isSameSiteTenantUrl } from '@/lib/tenant'
import { authService, TenantRedirectError } from '@/lib/auth'

// SOCAIAGENT-988: 学園の判別の移動先は、このサイト（親ドメインとそのサブドメイン）の URL だけ使う。
describe('isSameSiteTenantUrl', () => {
  it.each([
    ['ルートから学園へ', 'https://a.shukatsu-ai.jp/login', 'shukatsu-ai.jp', true],
    ['学園から別の学園へ', 'https://a.shukatsu-ai.jp/login', 'b.shukatsu-ai.jp', true],
    ['学園からルートへ', 'https://shukatsu-ai.jp/login', 'b.shukatsu-ai.jp', true],
    ['ローカル', 'http://a.localhost:3000/login', 'localhost:3000', true],
    ['別のサイト', 'https://evil.example.com/login', 'shukatsu-ai.jp', false],
    ['似た名前のサイト', 'https://a.evilshukatsu-ai.jp/login', 'shukatsu-ai.jp', false],
    ['javascript:', 'javascript:alert(1)', 'shukatsu-ai.jp', false],
    ['URL でない', 'not a url', 'shukatsu-ai.jp', false],
  ])('%s', (_, url, host, want) => {
    expect(isSameSiteTenantUrl(url, host)).toBe(want)
  })
})

describe('authService.register の拒否の理由', () => {
  const originalFetch = global.fetch
  afterEach(() => {
    global.fetch = originalFetch
  })

  it.each([
    ['outside_domain', 'tenant mismatch', /この学校のメールアドレスで登録してください/],
    ['email_unverified', 'tenant email not verified', /メールアドレスの確認を済ませてから/],
    ['other_school', 'tenant mismatch', /別の学校のページで使います/],
  ])('%s', async (reason, error, want) => {
    global.fetch = jest.fn().mockResolvedValue({ ok: false, status: 403, json: async () => ({ error, reason }) }) as unknown as typeof fetch
    const err = await authService.register('s@x.example.ac.jp', 'password123', '学生', '新卒', '', '', 'tok').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(TenantRedirectError)
    expect((err as Error).message).toMatch(want)
  })
})

describe('authService.register の学園の判別', () => {
  const originalFetch = global.fetch
  afterEach(() => {
    global.fetch = originalFetch
  })

  it('403 tenant mismatch は TenantRedirectError（所属の学校の URL つき）にする', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: false,
      status: 403,
      json: async () => ({ error: 'tenant mismatch', redirect_url: 'http://a.localhost/login' }),
    }) as unknown as typeof fetch
    const err = await authService
      .register('s@a.example.ac.jp', 'password123', '学生', '新卒', '', '', 'tok')
      .catch((e: unknown) => e)
    expect(err).toBeInstanceOf(TenantRedirectError)
    expect((err as TenantRedirectError).mismatch).toBe(true)
    expect((err as TenantRedirectError).redirectUrl).toBe('http://a.localhost/login')
  })
})

import { CompanyAuthHttpError, companyAuthService, isCompanyAuthExpired } from '@/lib/company/auth'

const me = { company_user_id: 1, company_id: 2, email: 'a@example.com', name: '担当', role: 'owner' }

function mockFetch(impl: () => Promise<unknown>) {
  global.fetch = jest.fn(impl) as unknown as typeof fetch
}

describe('companyAuthService.fetchMe', () => {
  it('200 のときは利用者を返す', async () => {
    mockFetch(async () => ({ ok: true, status: 200, json: async () => me }))
    await expect(companyAuthService.fetchMe()).resolves.toMatchObject({ company_user_id: 1 })
  })

  // 403 は /me ではアカウント無効化のとき（Backend の EchoCompanyAuth）だけ返るので認証切れ扱い
  it.each([401, 403])('%i は認証切れとして判定できる', async (status) => {
    mockFetch(async () => ({ ok: false, status, json: async () => ({}) }))
    const err = await companyAuthService.fetchMe().catch((e) => e)
    expect(isCompanyAuthExpired(err)).toBe(true)
    expect(err).toBeInstanceOf(CompanyAuthHttpError)
    expect(err.status).toBe(status)
  })

  it.each([500, 502, 503])('%i は認証切れにしない', async (status) => {
    mockFetch(async () => ({ ok: false, status, json: async () => ({}) }))
    const err = await companyAuthService.fetchMe().catch((e) => e)
    expect(err).toBeInstanceOf(CompanyAuthHttpError)
    expect(err.status).toBe(status)
    expect(isCompanyAuthExpired(err)).toBe(false)
  })

  it('通信失敗は認証切れにしない', async () => {
    mockFetch(async () => {
      throw new TypeError('Failed to fetch')
    })
    const err = await companyAuthService.fetchMe().catch((e) => e)
    expect(err).toBeInstanceOf(Error)
    expect(isCompanyAuthExpired(err)).toBe(false)
  })
})

import { calendarCallbackResult, companyCalendarService } from '@/lib/company/calendar'

jest.mock('@/lib/company/auth', () => ({
  companyAuthService: { getAuthHeaders: () => ({ 'X-Company-User-Token': 't' }) },
}))

// SOCAIAGENT-923: 企業のカレンダー連携
describe('calendarCallbackResult', () => {
  it.each([
    ['calendar_error=denied', 'Google の画面で許可されなかったため、連携していません。'],
    ['calendar_error=unknown_code', 'Google カレンダーと連携できませんでした。もう一度お試しください。'],
  ])('%s', (query, message) => {
    expect(calendarCallbackResult(new URLSearchParams(query))).toEqual({ severity: 'error', message })
  })

  it('完了コードを取り出す', () => {
    expect(calendarCallbackResult(new URLSearchParams('calendar_complete=abc'))).toEqual({ complete: 'abc' })
  })

  it('関係のないクエリなら null', () => {
    expect(calendarCallbackResult(new URLSearchParams('tab=1'))).toBeNull()
  })
})

describe('companyCalendarService.complete', () => {
  const realFetch = global.fetch
  afterEach(() => {
    global.fetch = realFetch
  })

  it('完了コードを企業トークン付きで送り、失敗はサーバーの文面を出す', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: false,
      status: 400,
      json: async () => ({ message: '別のアカウントで始めた連携です' }),
    }) as unknown as typeof fetch
    await expect(companyCalendarService.complete('abc')).rejects.toThrow('別のアカウントで始めた連携です')
    expect(global.fetch).toHaveBeenCalledWith(
      '/api/company-portal/calendar/oauth/complete',
      expect.objectContaining({
        method: 'POST',
        body: '{"code":"abc"}',
        headers: expect.objectContaining({ 'X-Company-User-Token': 't', 'Content-Type': 'application/json' }),
      }),
    )
  })
})

describe('companyCalendarService.startUrl', () => {
  const realFetch = global.fetch
  afterEach(() => {
    global.fetch = realFetch
  })

  const respond = (body: unknown) => {
    global.fetch = jest.fn().mockResolvedValue({ ok: true, status: 200, json: async () => body }) as unknown as typeof fetch
  }

  it('Google の同意画面の URL だけを返す', async () => {
    respond({ auth_url: 'https://accounts.google.com/o/oauth2/auth?state=x' })
    await expect(companyCalendarService.startUrl('google')).resolves.toBe('https://accounts.google.com/o/oauth2/auth?state=x')
    expect(global.fetch).toHaveBeenCalledWith('/api/company-portal/calendar/oauth/google/start', expect.anything())
  })

  it('Google 以外の URL へは遷移させない', async () => {
    respond({ auth_url: 'https://evil.example.com/' })
    await expect(companyCalendarService.startUrl('google')).rejects.toThrow('連携の開始に失敗しました')
  })
})

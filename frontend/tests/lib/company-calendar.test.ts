import { calendarCallbackResult, companyCalendarService } from '@/lib/company/calendar'

jest.mock('@/lib/company/auth', () => ({
  companyAuthService: { getAuthHeaders: () => ({ 'X-Company-User-Token': 't' }) },
}))

// SOCAIAGENT-923: 企業のカレンダー連携
describe('calendarCallbackResult', () => {
  it.each([
    ['calendar_connected=google', 'success', 'Google カレンダーと連携しました。'],
    ['calendar_error=denied', 'error', 'Google の画面で許可されなかったため、連携していません。'],
    ['calendar_error=unknown_code', 'error', 'Google カレンダーと連携できませんでした。もう一度お試しください。'],
  ])('%s', (query, severity, message) => {
    expect(calendarCallbackResult(new URLSearchParams(query))).toEqual({ severity, message })
  })

  it('関係のないクエリなら null', () => {
    expect(calendarCallbackResult(new URLSearchParams('tab=1'))).toBeNull()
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

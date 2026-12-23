/** @jest-environment jsdom */
import { render, waitFor } from '@testing-library/react'
import CompanyPortalDashboardPage from '@/app/company-portal/page'

const mockReplace = jest.fn()
jest.mock('next/navigation', () => ({ useRouter: () => ({ replace: mockReplace }) }))

describe('企業ホームの再同意フォールバック', () => {
  const originalFetch = global.fetch
  beforeEach(() => {
    window.history.replaceState({}, '', '/company-portal')
    window.sessionStorage.setItem('company_user', JSON.stringify({ company_user_id: 1 }))
    mockReplace.mockClear()
  })

  afterEach(() => {
    global.fetch = originalFetch
    window.sessionStorage.clear()
  })

  it('me が規約未同意を返した場合はログアウトせず再同意画面へ移る', async () => {
    const fetchMock = jest.fn().mockResolvedValue({
      ok: false, status: 403, json: async () => ({ code: 'TERMS_CONSENT_REQUIRED' }),
    })
    global.fetch = fetchMock
    render(<CompanyPortalDashboardPage />)

    await waitFor(() => expect(mockReplace).toHaveBeenCalledWith('/terms/consent?portal=company&returnTo=%2Fcompany-portal'))
    expect(window.sessionStorage.getItem('company_user')).not.toBeNull()
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(fetchMock.mock.calls[0][0]).toBe('/api/company-auth/me')
  })

  it('通常の403は従来どおりログインへ戻る', async () => {
    const fetchMock = jest.fn().mockResolvedValue({
      ok: false, status: 403, json: async () => ({ code: 'FORBIDDEN' }),
    })
    global.fetch = fetchMock
    render(<CompanyPortalDashboardPage />)

    await waitFor(() => expect(mockReplace).toHaveBeenCalledWith('/company-portal/sign-in'))
    expect(window.sessionStorage.getItem('company_user')).toBeNull()
    expect(fetchMock).toHaveBeenCalledWith('/api/company-auth/session', expect.objectContaining({ method: 'DELETE' }))
  })
})

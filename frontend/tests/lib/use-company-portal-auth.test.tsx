/** @jest-environment jsdom */

import { act, renderHook, waitFor } from '@testing-library/react'
import { useCompanyPortalAuth } from '@/lib/company/use-company-portal-auth'
import { CompanyAuthHttpError, companyAuthService } from '@/lib/company/auth'
import { TermsConsentRequiredError } from '@/lib/terms'

const mockReplace = jest.fn()
// 実物の useRouter と同じく、毎回同じ router を返す
const mockRouter = { replace: mockReplace }
jest.mock('next/navigation', () => ({
  useRouter: () => mockRouter,
}))

const me = { company_user_id: 1, company_id: 2, email: 'a@example.com', name: '担当', role: 'owner' as const }

function setup({ stored = true }: { stored?: boolean } = {}) {
  jest.spyOn(companyAuthService, 'getStoredUser').mockReturnValue(stored ? me : null)
  const logout = jest.spyOn(companyAuthService, 'logout').mockResolvedValue(undefined)
  const fetchMe = jest.spyOn(companyAuthService, 'fetchMe')
  return { logout, fetchMe }
}

describe('useCompanyPortalAuth', () => {
  beforeEach(() => {
    jest.restoreAllMocks()
    mockReplace.mockClear()
  })

  it('200 のとき ready になる', async () => {
    const { logout, fetchMe } = setup()
    fetchMe.mockResolvedValue(me)
    const { result } = renderHook(() => useCompanyPortalAuth())
    expect(result.current.status).toBe('loading')
    await waitFor(() => expect(result.current.status).toBe('ready'))
    expect(result.current.status === 'ready' && result.current.me.company_user_id).toBe(1)
    expect(logout).not.toHaveBeenCalled()
    expect(mockReplace).not.toHaveBeenCalled()
  })

  it.each([401, 403])('%i はログアウトしてサインインへ移る', async (status) => {
    const { logout, fetchMe } = setup()
    fetchMe.mockRejectedValue(new CompanyAuthHttpError(status))
    renderHook(() => useCompanyPortalAuth())
    await waitFor(() => expect(mockReplace).toHaveBeenCalledWith('/company-portal/sign-in'))
    expect(logout).toHaveBeenCalledTimes(1)
  })

  it('規約の再同意が必要なときはログアウトせず同意画面へ移る', async () => {
    const { logout, fetchMe } = setup()
    fetchMe.mockRejectedValue(new TermsConsentRequiredError())
    renderHook(() => useCompanyPortalAuth())
    await waitFor(() => expect(mockReplace).toHaveBeenCalledTimes(1))
    expect(mockReplace.mock.calls[0][0]).not.toBe('/company-portal/sign-in')
    expect(logout).not.toHaveBeenCalled()
  })

  it.each([500, 502, 503])('%i はログアウトせず error になる', async (status) => {
    const { logout, fetchMe } = setup()
    fetchMe.mockRejectedValue(new CompanyAuthHttpError(status))
    const { result } = renderHook(() => useCompanyPortalAuth())
    await waitFor(() => expect(result.current.status).toBe('error'))
    expect(logout).not.toHaveBeenCalled()
    expect(mockReplace).not.toHaveBeenCalled()
  })

  it('通信失敗（fetch が reject）はログアウトせず error になる', async () => {
    const { logout } = setup()
    const original = global.fetch
    global.fetch = jest.fn().mockRejectedValue(new TypeError('Failed to fetch')) as unknown as typeof fetch
    const { result } = renderHook(() => useCompanyPortalAuth())
    await waitFor(() => expect(result.current.status).toBe('error'))
    expect(logout).not.toHaveBeenCalled()
    global.fetch = original
  })

  it('error から retry で成功すると ready になる', async () => {
    const { fetchMe } = setup()
    fetchMe.mockRejectedValueOnce(new CompanyAuthHttpError(503)).mockResolvedValueOnce(me)
    const { result } = renderHook(() => useCompanyPortalAuth())
    await waitFor(() => expect(result.current.status).toBe('error'))
    act(() => {
      if (result.current.status === 'error') result.current.retry()
    })
    await waitFor(() => expect(result.current.status).toBe('ready'))
    expect(fetchMe).toHaveBeenCalledTimes(2)
  })

  it('保存済みユーザーが無ければ fetchMe せずサインインへ移る', async () => {
    const { fetchMe } = setup({ stored: false })
    renderHook(() => useCompanyPortalAuth())
    await waitFor(() => expect(mockReplace).toHaveBeenCalledWith('/company-portal/sign-in'))
    expect(fetchMe).not.toHaveBeenCalled()
  })
})

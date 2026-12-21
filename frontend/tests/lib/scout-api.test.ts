/** @jest-environment jsdom */

import { studentScoutService } from '@/lib/scout/api'
import { UserFacingApiError } from '@/lib/user-facing-error'

jest.mock('@/lib/auth', () => ({
  authService: {
    ensureFreshUserToken: jest.fn().mockResolvedValue(undefined),
    getUserFetchHeaders: () => ({ 'X-User-Token': 'user-jwt' }),
  },
}))

function mockFetch(body: unknown, status = 200) {
  const fetchMock = jest.fn().mockResolvedValue({
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  })
  global.fetch = fetchMock as unknown as typeof fetch
  return fetchMock
}

describe('studentScoutService', () => {
  it('受信一覧は認証ヘッダーと limit/offset を付けて取得する', async () => {
    const fetchMock = mockFetch({ items: [], total: 0, blocked_company_ids: [] })

    await studentScoutService.list({ limit: 30, offset: 30 })

    expect(fetchMock).toHaveBeenCalledWith(
      `/api/bff/user/scouts?limit=30&offset=30`,
      expect.objectContaining({
        headers: expect.objectContaining({ 'X-User-Token': 'user-jwt' }),
      }),
    )
  })

  it('既読・辞退・ブロックは本番のAPIへ送る', async () => {
    const fetchMock = mockFetch({ id: 4, company_id: 8, status: 'viewed', message: '本文' })

    await studentScoutService.view(4)
    await studentScoutService.accept(4)
    await studentScoutService.decline(4)
    fetchMock.mockResolvedValueOnce({
      ok: true,
      status: 204,
      json: async () => undefined,
    })
    await studentScoutService.blockCompany(8)

    const urls = fetchMock.mock.calls.map((call) => call[0] as string)
    expect(urls).toEqual([
      `/api/bff/user/scouts/4/view`,
      `/api/bff/user/scouts/4/accept`,
      `/api/bff/user/scouts/4/decline`,
      `/api/bff/user/scout-blocks`,
    ])
    const methods = fetchMock.mock.calls.map((call) => (call[1] as RequestInit).method)
    expect(methods).toEqual(['POST', 'POST', 'POST', 'POST'])
    const blockBody = JSON.parse((fetchMock.mock.calls[3][1] as RequestInit).body as string)
    expect(blockBody).toEqual({ company_id: 8 })
    for (const call of fetchMock.mock.calls) {
      expect((call[1] as RequestInit).headers).toEqual(
        expect.objectContaining({ 'X-User-Token': 'user-jwt' }),
      )
    }
  })

  it.each([
    [404, 'NOT_FOUND', 'スカウトが見つかりません', () => studentScoutService.decline(4)],
    [422, 'VALIDATION_ERROR', '辞退したスカウトは承諾できません', () => studentScoutService.accept(4)],
    [422, 'VALIDATION_ERROR', '企業が指定されていません', () => studentScoutService.blockCompany(8)],
  ] as const)('HTTP %i の Backend 応答から既知の理由を画面へ返す', async (status, code, error, request) => {
    mockFetch({ error, code }, status)

    await expect(request()).rejects.toEqual(new UserFacingApiError(error, status))
  })

  it('message フィールドでも既知の理由を画面へ返す', async () => {
    const message = 'スカウトが見つかりません'
    mockFetch({ message }, 404)

    await expect(studentScoutService.view(4)).rejects.toEqual(new UserFacingApiError(message, 404))
  })

  it.each([
    [404, 'Not Found'],
    [422, 'unknown validation detail'],
    [500, '辞退したスカウトは承諾できません'],
  ])('HTTP %i の既知でない理由は汎用エラーにする', async (status, error) => {
    mockFetch({ error }, status)

    await expect(studentScoutService.accept(4)).rejects.toThrow('リクエストに失敗しました')
  })
})

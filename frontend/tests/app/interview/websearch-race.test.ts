/**
 * @jest-environment jsdom
 */
import { act, renderHook } from '@testing-library/react'
import { useInterviewCompanySearch } from '@/app/interview/hooks/useInterviewCompanySearch'

function json(body: unknown): Response {
  return { ok: true, json: async () => body } as Response
}

describe('useInterviewCompanySearch', () => {
  const originalFetch = global.fetch
  const fetchMock = jest.fn<ReturnType<typeof fetch>, Parameters<typeof fetch>>()

  beforeEach(() => {
    jest.useFakeTimers()
    fetchMock.mockReset()
    global.fetch = fetchMock
  })

  afterEach(() => {
    global.fetch = originalFetch
    jest.useRealTimers()
  })

  it('登録企業は前後の空白を除いた検索語で取得し、古い本文が後から届いても破棄する', async () => {
    let finishOld = (_: unknown) => {}
    const oldBody = new Promise((resolve) => { finishOld = resolve })
    const oldJson = jest.fn(() => oldBody)
    fetchMock
      .mockResolvedValueOnce({ ok: true, json: oldJson } as unknown as Response)
      .mockResolvedValueOnce(json({ companies: [{ id: 2, name: '新しい企業' }] }))
    const { result } = renderHook(() => useInterviewCompanySearch(false))

    act(() => result.current.setCompanySearch(' 古い '))
    await act(() => jest.advanceTimersByTimeAsync(400))
    expect(oldJson).toHaveBeenCalledTimes(1)
    expect(new URLSearchParams(String(fetchMock.mock.calls[0][0]).split('?')[1]).get('name')).toBe('古い')

    act(() => result.current.setCompanySearch('新しい'))
    await act(() => jest.advanceTimersByTimeAsync(400))
    expect(result.current.allCompanies).toEqual([{ id: 2, name: '新しい企業' }])

    await act(async () => finishOld({ companies: [{ id: 1, name: '古い企業' }] }))
    expect(result.current.allCompanies).toEqual([{ id: 2, name: '新しい企業' }])
  })

  it('Web検索は空白のみなら送信せず、正常な0件と取得失敗を区別して再試行できる', async () => {
    fetchMock
      .mockResolvedValueOnce(json({ results: [] }))
      .mockResolvedValueOnce({ ok: false, status: 429 } as Response)
      .mockResolvedValueOnce(json({ results: [{ name: '企業', description: '' }] }))
    const { result } = renderHook(() => useInterviewCompanySearch(false))
    act(() => {
      result.current.setCompanySourceTab('web')
      result.current.setCompanySearch('  ')
    })
    await act(() => jest.advanceTimersByTimeAsync(500))
    expect(fetchMock).not.toHaveBeenCalled()

    act(() => result.current.setCompanySearch(' 企業 '))
    await act(() => jest.advanceTimersByTimeAsync(500))
    expect(fetchMock.mock.calls[0][0]).toBe('/api/companies/web-search?q=' + encodeURIComponent('企業'))
    expect(result.current.webSearchResults).toEqual([])
    expect(result.current.webSearchError).toBeNull()

    act(() => result.current.retryWebSearch())
    await act(() => jest.advanceTimersByTimeAsync(500))
    expect(result.current.webSearchError).toContain('検索の回数が多すぎます')

    act(() => result.current.retryWebSearch())
    await act(() => jest.advanceTimersByTimeAsync(500))
    expect(result.current.webSearchResults).toEqual([{ name: '企業', description: '' }])
    expect(result.current.webSearchError).toBeNull()
  })

  it('検索先を切り替えたら進行中のWeb検索を中断する', async () => {
    fetchMock
      .mockImplementationOnce(() => new Promise(() => {}))
      .mockResolvedValueOnce(json({ companies: [{ id: 2, name: '登録企業' }] }))
    const { result } = renderHook(() => useInterviewCompanySearch(false))
    act(() => {
      result.current.setCompanySourceTab('web')
      result.current.setCompanySearch('登録')
    })
    await act(() => jest.advanceTimersByTimeAsync(500))
    const signal = fetchMock.mock.calls[0][1]?.signal
    expect(signal?.aborted).toBe(false)

    act(() => result.current.setCompanySourceTab('db'))
    expect(signal?.aborted).toBe(true)
    await act(() => jest.advanceTimersByTimeAsync(400))
    expect(result.current.allCompanies).toEqual([{ id: 2, name: '登録企業' }])
  })
})

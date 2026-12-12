/**
 * @jest-environment jsdom
 */
import { renderHook, waitFor } from '@testing-library/react'
import { useCompanyStageContext } from '@/app/interview/hooks/useCompanyStageContext'

// SOCAIAGENT-853: 企業の募集職種と、予定にある次の面接の段階を取る。失敗しても選択を止めない。
describe('useCompanyStageContext', () => {
  const originalFetch = global.fetch
  afterEach(() => { global.fetch = originalFetch })

  const json = (body: unknown, ok = true) => Promise.resolve({ ok, json: async () => body } as Response)
  const future = new Date(Date.now() + 86_400_000).toISOString()

  it('募集職種と予定の段階を返す', async () => {
    global.fetch = jest.fn((input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/job-positions')) return json({ positions: [{ id: 1, title: '組込みエンジニア' }] })
      if (url.includes('/api/schedule')) return json([{ company_name: 'A社', stage: '2次面接', scheduled_at: future }])
      return json({})
    }) as unknown as typeof fetch

    const { result } = renderHook(() => useCompanyStageContext(3, 'A社'))
    await waitFor(() => {
      expect(result.current.positions).toEqual([{ id: 1, title: '組込みエンジニア' }])
      expect(result.current.scheduledStage).toBe('second')
    })
  })

  it('取得に失敗したら、募集職種なし・段階は指定なし（従来どおり）', async () => {
    global.fetch = jest.fn(() => json({ error: 'x' }, false)) as unknown as typeof fetch
    const { result } = renderHook(() => useCompanyStageContext(3, 'A社'))
    await waitFor(() => expect(global.fetch).toHaveBeenCalledTimes(2))
    expect(result.current.positions).toEqual([])
    expect(result.current.scheduledStage).toBe('')
  })

  it('DB 未登録の企業（id=0）は募集職種を取りに行かない', async () => {
    global.fetch = jest.fn(() => json([])) as unknown as typeof fetch
    renderHook(() => useCompanyStageContext(0, 'Web検索の会社'))
    await waitFor(() => expect(global.fetch).toHaveBeenCalledTimes(1))
    expect(String((global.fetch as jest.Mock).mock.calls[0][0])).toContain('/api/schedule')
  })

  it('企業を切り替えたら、遅れて返った前の企業の募集職種で上書きしない', async () => {
    let releaseOld: (v: Response) => void = () => {}
    global.fetch = jest.fn((input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/companies/1/')) return new Promise<Response>((resolve) => { releaseOld = resolve })
      if (url.includes('/companies/2/')) return json({ positions: [{ id: 9, title: '新しい会社の職種' }] })
      return json([])
    }) as unknown as typeof fetch

    const { result, rerender } = renderHook(({ id, name }) => useCompanyStageContext(id, name), {
      initialProps: { id: 1, name: '旧社' },
    })
    rerender({ id: 2, name: '新社' })
    await waitFor(() => expect(result.current.positions).toEqual([{ id: 9, title: '新しい会社の職種' }]))
    releaseOld({ ok: true, json: async () => ({ positions: [{ id: 5, title: '古い会社の職種' }] }) } as Response)
    await new Promise((r) => setTimeout(r, 0))
    expect(result.current.positions).toEqual([{ id: 9, title: '新しい会社の職種' }])
  })
})

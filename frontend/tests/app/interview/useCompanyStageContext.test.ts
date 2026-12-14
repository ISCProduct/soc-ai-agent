/**
 * @jest-environment jsdom
 */
import { act, renderHook, waitFor } from '@testing-library/react'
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
      expect(result.current.scheduled).toEqual({ companyName: 'A社', stage: 'second' })
    })
  })

  // CodeRabbit 4903475485: 失敗を正常な0件と区別し、取得ごとのエラーと再試行を返す
  it('取得に失敗したら、0件とは区別してエラーを返し、再試行で取り直せる', async () => {
    let fail = true
    global.fetch = jest.fn((input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/job-positions')) return fail ? json({ error: 'x' }, false) : json({ positions: [{ id: 1, title: '組込み' }] })
      if (fail) return Promise.reject(new TypeError('network'))
      return json([{ company_name: 'A社', stage: '2次面接', scheduled_at: future }])
    }) as unknown as typeof fetch
    const { result } = renderHook(() => useCompanyStageContext(3, 'A社'))
    await waitFor(() => {
      expect(result.current.positionsError).toBe(true)
      expect(result.current.scheduleError).toBe(true)
    })
    expect(result.current.positions).toEqual([])
    // 予定が読めないあいだは段階を決めない（取り直せたら選べるように）
    expect(result.current.scheduled).toBeNull()

    fail = false
    act(() => {
      result.current.retryPositions()
      result.current.retrySchedule()
    })
    await waitFor(() => {
      expect(result.current.positions).toEqual([{ id: 1, title: '組込み' }])
      expect(result.current.scheduled).toEqual({ companyName: 'A社', stage: 'second' })
    })
    expect(result.current.positionsError).toBe(false)
    expect(result.current.scheduleError).toBe(false)
  })

  it('正常に0件なら、エラーにしない', async () => {
    global.fetch = jest.fn((input: RequestInfo | URL) =>
      String(input).includes('/job-positions') ? json({ positions: [] }) : json([])) as unknown as typeof fetch
    const { result } = renderHook(() => useCompanyStageContext(3, 'A社'))
    await waitFor(() => expect(result.current.scheduled).toEqual({ companyName: 'A社', stage: '' }))
    await waitFor(() => expect(global.fetch).toHaveBeenCalledTimes(2))
    expect(result.current.positionsError).toBe(false)
    expect(result.current.scheduleError).toBe(false)
  })

  it('予定は最初に1回だけ取り、企業名が変わったら手元の予定から段階を出し直す', async () => {
    global.fetch = jest.fn((input: RequestInfo | URL) => {
      if (String(input).includes('/api/schedule')) {
        return json([
          { company_name: 'A社', stage: '2次面接', scheduled_at: future },
          { company_name: 'B社', stage: '最終面接', scheduled_at: future },
        ])
      }
      return json({ positions: [] })
    }) as unknown as typeof fetch
    const { result, rerender } = renderHook(({ name }) => useCompanyStageContext(0, name), { initialProps: { name: 'A社' } })
    await waitFor(() => expect(result.current.scheduled).toEqual({ companyName: 'A社', stage: 'second' }))
    rerender({ name: 'B社' })
    expect(result.current.scheduled).toEqual({ companyName: 'B社', stage: 'final' })
    const scheduleCalls = (global.fetch as jest.Mock).mock.calls.filter((c) => String(c[0]).includes('/api/schedule'))
    expect(scheduleCalls).toHaveLength(1)
  })

  it('予定を取り終えるまでは null（初期選択をまだ適用しない）', () => {
    global.fetch = jest.fn(() => new Promise(() => {})) as unknown as typeof fetch
    const { result } = renderHook(() => useCompanyStageContext(0, 'A社'))
    expect(result.current.scheduled).toBeNull()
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
  // CodeRabbit: 応答本文の読み取り中もタイムアウトを効かせ、止まったらエラーにして再試行できるようにする
  it('本文の読み取りが止まっても、タイムアウトでエラーを返す', async () => {
    jest.useFakeTimers()
    try {
      // 本文は返らず、中断（abort）されたときだけ失敗する（実際の fetch と同じ）
      global.fetch = jest.fn((_input: RequestInfo | URL, init?: RequestInit) => Promise.resolve({
        ok: true,
        status: 200,
        json: () => new Promise((_resolve, reject) => {
          init?.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))
        }),
      } as Response)) as unknown as typeof fetch
      const { result } = renderHook(() => useCompanyStageContext(3, 'A社'))
      // ヘッダーを受け取り、本文の読み取りに入るまで進めてから、タイムアウトの時間を過ぎさせる
      await act(async () => { await Promise.resolve() })
      await act(async () => { jest.advanceTimersByTime(16_000) })
      await act(async () => { await Promise.resolve() })
      expect(result.current.positionsError).toBe(true)
      expect(result.current.scheduleError).toBe(true)
    } finally {
      jest.useRealTimers()
    }
  })
})

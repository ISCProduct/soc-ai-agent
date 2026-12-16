/** @jest-environment jsdom */
import { act, renderHook, waitFor } from '@testing-library/react'
import { useCostData } from '@/app/admin/costs/hooks/useCostData'
import type { BreakdownAxis, DayRange } from '@/app/admin/costs/cost-types'

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((done) => { resolve = done })
  return { promise, resolve }
}

type Filters = { days: DayRange; axis: BreakdownAxis }

describe('useCostData', () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
  })

  it.each([
    { result: '集計結果', body: '{"breakdown":[{"key":"古い内訳"}]}' },
    { result: 'エラー', body: '{"error":"古いリクエストのエラー"}' },
  ])('期間と内訳の軸の変更後に古い $result が届いても反映しない', async ({ body }) => {
    const oldest = deferred<string>()
    const intermediate = deferred<string>()
    const latest = deferred<string>()
    const requests = [
      ['/api/admin/costs/breakdown?by=feature&days=30', oldest],
      ['/api/admin/costs/breakdown?by=feature&days=7', intermediate],
      ['/api/admin/costs/breakdown?by=provider&days=7', latest],
    ] as const
    const readBody = jest.fn((url: string) =>
      requests.find(([path]) => path === url)?.[1].promise ?? Promise.resolve('{}'),
    )
    const signals = new Map<string, AbortSignal>()
    global.fetch = jest.fn(async (input: RequestInfo | URL, options?: RequestInit) => {
      const url = String(input)
      if (options?.signal) signals.set(url, options.signal)
      // 本文の待機は中断を無視し、古い処理が後から終わるケースを再現する。
      return { text: () => readBody(url) } as Response
    })

    const { result, rerender } = renderHook(
      ({ days, axis }: Filters) => useCostData('admin@example.com', days, axis),
      { initialProps: { days: 30, axis: 'feature' } },
    )
    await waitFor(() => expect(readBody).toHaveBeenCalledWith(requests[0][0]))
    rerender({ days: 7, axis: 'feature' })
    await waitFor(() => expect(readBody).toHaveBeenCalledWith(requests[1][0]))
    rerender({ days: 7, axis: 'provider' })
    await waitFor(() => expect(readBody).toHaveBeenCalledWith(requests[2][0]))

    expect(signals.get(requests[0][0])?.aborted).toBe(true)
    expect(signals.get(requests[1][0])?.aborted).toBe(true)
    await act(async () => intermediate.resolve(body))
    expect(result.current).toMatchObject({ loading: true, breakdown: [], error: '' })

    await act(async () => latest.resolve('{"breakdown":[{"key":"最新の内訳"}]}'))
    expect(result.current).toMatchObject({ loading: false, breakdown: [{ key: '最新の内訳' }], error: '' })

    await act(async () => oldest.resolve(body))
    expect(result.current).toMatchObject({ loading: false, breakdown: [{ key: '最新の内訳' }], error: '' })
  })
})

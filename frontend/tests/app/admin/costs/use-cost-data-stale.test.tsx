/**
 * @jest-environment jsdom
 */
import { act, renderHook, waitFor } from '@testing-library/react'
import { useCostData } from '@/app/admin/costs/hooks/useCostData'
import type { BreakdownAxis, DayRange } from '@/app/admin/costs/cost-types'

// SOCAIAGENT-1079: 期間・内訳の軸を続けて変えたとき、古い応答で表示を上書きしない

type Reply = { ok: boolean; status: number; text: () => Promise<string> }
const reply = (body: unknown): Reply => ({ ok: true, status: 200, text: async () => JSON.stringify(body) })

type Held = { resolve: () => void; abortError: () => void }

/** days=7 / by=feature の要求だけ保留し、後から成功または AbortError で返せるようにする。 */
function setup() {
  const held: Held[] = []
  const signals: AbortSignal[] = []
  const fn = jest.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (init?.signal) signals.push(init.signal)
    const body = url.includes('/daily')
      ? { daily: [{ date: url.includes('days=30') ? '2026-12-30' : '2026-12-07', total_cost_usd: 1, total_tokens: 1, call_count: 1 }] }
      : url.includes('/breakdown')
        ? { breakdown: [{ key: /by=(\w+)/.exec(url)?.[1] ?? '', total_cost_usd: 1, total_tokens: 1, call_count: 1 }] }
        : {}
    if (!url.includes('days=7') && !url.includes('by=feature')) return Promise.resolve(reply(body))
    return new Promise<Reply>((resolve, reject) => {
      held.push({ resolve: () => resolve(reply(body)), abortError: () => reject(new DOMException('aborted', 'AbortError')) })
    })
  })
  global.fetch = fn as unknown as typeof fetch
  return { held, signals }
}

const originalFetch = global.fetch
afterEach(() => {
  global.fetch = originalFetch
})

type Props = { days: DayRange; axis: BreakdownAxis }

describe('useCostData', () => {
  it('期間を 7 日 → 30 日と変え、7 日の応答が後から返っても 30 日分を出す', async () => {
    const { held } = setup()
    const { result, rerender } = renderHook(({ days, axis }: Props) => useCostData('a@example.com', days, axis), {
      initialProps: { days: 7, axis: 'provider' },
    })
    rerender({ days: 30, axis: 'provider' })
    await waitFor(() => expect(result.current.daily[0]?.date).toBe('2026-12-30'))

    // 古い要求の応答（成功）を返す。中断済みなので反映しない
    await act(async () => { held.forEach((h) => h.resolve()) })
    expect(result.current.daily[0]?.date).toBe('2026-12-30')
    expect(result.current.loading).toBe(false)
    expect(result.current.error).toBe('')
  })

  it('内訳の軸を続けて変えたら、最後に選んだ軸の内訳を出す', async () => {
    const { held } = setup()
    const { result, rerender } = renderHook(({ days, axis }: Props) => useCostData('a@example.com', days, axis), {
      initialProps: { days: 30, axis: 'feature' },
    })
    rerender({ days: 30, axis: 'model' })
    await waitFor(() => expect(result.current.breakdown[0]?.key).toBe('model'))

    await act(async () => { held.forEach((h) => h.resolve()) })
    expect(result.current.breakdown[0]?.key).toBe('model')
  })

  it('中断した要求の AbortError はエラーにしない', async () => {
    const { held } = setup()
    const { result, rerender } = renderHook(({ days, axis }: Props) => useCostData('a@example.com', days, axis), {
      initialProps: { days: 7, axis: 'provider' },
    })
    rerender({ days: 30, axis: 'provider' })
    await waitFor(() => expect(result.current.daily[0]?.date).toBe('2026-12-30'))

    // 中断に伴う AbortError だけを返す
    await act(async () => { held.forEach((h) => h.abortError()) })
    expect(result.current.error).toBe('')
    expect(result.current.loading).toBe(false)
  })

  it('画面を離れたら読み込み中の要求を中断する', async () => {
    const { signals } = setup()
    const { unmount } = renderHook(() => useCostData('a@example.com', 7, 'provider'))
    await waitFor(() => expect(signals.length).toBe(4))
    unmount()
    expect(signals.every((s) => s.aborted)).toBe(true)
  })
})

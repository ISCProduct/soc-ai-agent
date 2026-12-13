/**
 * @jest-environment jsdom
 */
import { act, renderHook, waitFor } from '@testing-library/react'
import { useResumeReference } from '@/app/interview/hooks/useResumeReference'
import { fetchResumeStatus } from '@/lib/resume-reminder'

jest.mock('@/lib/resume-reminder', () => ({ fetchResumeStatus: jest.fn() }))
const mockFetch = fetchResumeStatus as jest.MockedFunction<typeof fetchResumeStatus>

const status = (has: boolean) => ({ has_document: has, latest_score: null, needs_attention: false })

// #2274 Q2・Q4: 表示した（履歴書あり・取得失敗）ときだけ参照を送り、取得中・未登録では送らない
describe('useResumeReference', () => {
  beforeEach(() => mockFetch.mockReset())

  it.each([
    ['履歴書あり', () => Promise.resolve(status(true)), true],
    ['未登録', () => Promise.resolve(status(false)), false],
    ['取得失敗は安全側で表示する', () => Promise.reject(new Error('x')), true],
  ] as const)('%s', async (_name, impl, wantVisible) => {
    mockFetch.mockImplementation(impl)
    const { result } = renderHook(() => useResumeReference(true))
    await waitFor(() => expect(mockFetch).toHaveBeenCalledTimes(1))
    await waitFor(() => expect(result.current.visible).toBe(wantVisible))
    expect(result.current.resumeReference).toBe(wantVisible)
  })

  it('取得中は表示せず、参照も送らない', () => {
    mockFetch.mockImplementation(() => new Promise(() => {}))
    const { result } = renderHook(() => useResumeReference(true))
    expect(result.current.visible).toBe(false)
    expect(result.current.resumeReference).toBe(false)
  })

  it('ロビーに入るまで取得しない・入ったら1回だけ取得する', async () => {
    mockFetch.mockResolvedValue(status(true))
    const { rerender } = renderHook(({ active }) => useResumeReference(active), { initialProps: { active: false } })
    expect(mockFetch).not.toHaveBeenCalled()
    rerender({ active: true })
    rerender({ active: false })
    rerender({ active: true })
    await waitFor(() => expect(mockFetch).toHaveBeenCalledTimes(1))
  })

  it('取得中にロビーを離れて戻っても、取得結果を使う', async () => {
    let resolve: (v: ReturnType<typeof status>) => void = () => {}
    mockFetch.mockImplementation(() => new Promise((r) => { resolve = r }))
    const { result, rerender } = renderHook(({ active }) => useResumeReference(active), { initialProps: { active: true } })
    rerender({ active: false })
    rerender({ active: true })
    await act(async () => { resolve(status(true)) })
    expect(result.current.visible).toBe(true)
  })

  it('ロビーを出たあとに取得が終わっても、参照を有効にしない', async () => {
    let resolve: (v: ReturnType<typeof status>) => void = () => {}
    mockFetch.mockImplementation(() => new Promise((r) => { resolve = r }))
    const { result, rerender } = renderHook(({ active }) => useResumeReference(active), { initialProps: { active: true } })
    rerender({ active: false })
    await act(async () => { resolve(status(true)) })
    expect(result.current.visible).toBe(false)
    expect(result.current.resumeReference).toBe(false)

    // 次にロビーへ入ったら取り直す
    mockFetch.mockResolvedValue(status(true))
    rerender({ active: true })
    await waitFor(() => expect(result.current.visible).toBe(true))
    expect(mockFetch).toHaveBeenCalledTimes(2)
  })

  it('ロビーを出たあとに取得が失敗しても、表示しない（参照を有効にしない）', async () => {
    let reject: (e: Error) => void = () => {}
    mockFetch.mockImplementation(() => new Promise((_r, j) => { reject = j }))
    const { result, rerender } = renderHook(({ active }) => useResumeReference(active), { initialProps: { active: true } })
    rerender({ active: false })
    await act(async () => { reject(new Error('x')) })
    expect(result.current.visible).toBe(false)
    expect(result.current.resumeReference).toBe(false)
  })

  it('チェックを外したら参照を送らない', async () => {
    mockFetch.mockResolvedValue(status(true))
    const { result } = renderHook(() => useResumeReference(true))
    await waitFor(() => expect(result.current.visible).toBe(true))
    act(() => result.current.setEnabled(false))
    expect(result.current.resumeReference).toBe(false)
  })
})

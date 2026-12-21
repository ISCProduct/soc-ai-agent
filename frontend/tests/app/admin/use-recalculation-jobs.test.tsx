/** @jest-environment jsdom */
import { act, renderHook, waitFor } from '@testing-library/react'
import { useRecalculationJobs } from '@/app/admin/user-score-recalculation/hooks/useRecalculationJobs'

jest.mock('@/lib/auth', () => ({
  authService: { getAdminFetchHeaders: () => ({}) },
}))

const originalFetch = global.fetch
const api = '/api/admin/user-score-recalculation'
const preview = {
  calculation_version: 'v2',
  eligible_sessions: 3,
  unsupported_sessions: 0,
  estimated_llm_calls: 3,
  estimated_cost_usd: 0.01,
  cost_estimate_note: '',
  active_job: null,
}
const running = {
  id: 7,
  calculation_version: 'v2',
  status: 'running',
  total_sessions: 3,
  processed_sessions: 0,
  failed_sessions: 0,
  estimated_cost_usd: 0.01,
}

function response(body: unknown, status = 200) {
  return { ok: status < 400, status, json: async () => body }
}

afterEach(() => {
  global.fetch = originalFetch
  window.localStorage.clear()
})

it('開始後に実行中の状態を追跡し、完了したバッチで止まる', async () => {
  const completed = { ...running, status: 'completed', processed_sessions: 3, failed_sessions: 1, last_error: 'no_scores' }
  const fetchMock = jest.fn()
    .mockResolvedValueOnce(response(preview))
    .mockResolvedValueOnce(response(running))
    .mockResolvedValueOnce(response({ ...running, processed_sessions: 1 }))
    .mockResolvedValueOnce(response(completed))
  global.fetch = fetchMock

  const { result } = renderHook(() => useRecalculationJobs())
  await waitFor(() => expect(result.current.loading).toBe(false))
  await act(async () => { await result.current.startJob() })

  expect(result.current.job).toEqual(completed)
  expect(result.current.processing).toBe(false)
  expect(result.current.error).toBe('')
  expect(window.localStorage.getItem('user-score-recalculation-job')).toBe('7')
  expect(fetchMock.mock.calls.map(([url, init]) => [url, init.method])).toEqual([
    [`${api}/preview`, 'GET'],
    [`${api}/jobs`, 'POST'],
    [`${api}/jobs/7/run`, 'POST'],
    [`${api}/jobs/7/run`, 'POST'],
  ])
})

it.each([
  [response({ message: 'バッチ実行エラー' }, 500), 'バッチ実行エラー'],
  [response({ status: 'running' }), '再計算の進捗を読み取れませんでした'],
])('実行応答が失敗した場合はバッチを止めてエラーを返す (%#)', async (runResponse, error) => {
  const fetchMock = jest.fn()
    .mockResolvedValueOnce(response(preview))
    .mockResolvedValueOnce(response(running))
    .mockResolvedValueOnce(runResponse)
  global.fetch = fetchMock

  const { result } = renderHook(() => useRecalculationJobs())
  await waitFor(() => expect(result.current.loading).toBe(false))
  await act(async () => { await result.current.startJob() })

  expect(result.current.job).toMatchObject({ id: 7, status: 'running', processed_sessions: 0 })
  expect(result.current.processing).toBe(false)
  expect(result.current.error).toBe(error)
  expect(fetchMock).toHaveBeenCalledTimes(3)
})

it('別の管理者の実行中ジョブは表示だけ行い、自動実行しない', async () => {
  window.localStorage.setItem('user-score-recalculation-job', '8')
  const fetchMock = jest.fn().mockResolvedValueOnce(response({ ...preview, active_job: running }))
  global.fetch = fetchMock

  const { result } = renderHook(() => useRecalculationJobs())
  await waitFor(() => expect(result.current.loading).toBe(false))

  expect(result.current.job).toMatchObject({ id: 7, status: 'running' })
  expect(result.current.processing).toBe(false)
  expect(fetchMock).toHaveBeenCalledTimes(1)
})

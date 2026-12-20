/**
 * @jest-environment ./tests/env/jsdom-asia-tokyo.ts
 */
import { act, renderHook, waitFor } from '@testing-library/react'
import { useSchedules } from '@/app/schedule/hooks/useSchedules'

const event = {
  id: 7,
  user_id: 1,
  company_name: 'テスト商事',
  stage: '書類選考',
  title: '',
  scheduled_at: '2026-12-16T01:00:00.000Z',
  notes: '',
  created_at: '2026-12-01T00:00:00.000Z',
  updated_at: '2026-12-01T00:00:00.000Z',
}

const originalFetch = global.fetch
const fetchMock = jest.fn()
const eventList = (events: (typeof event)[]) => ({ ok: true, json: async () => events })

beforeEach(() => {
  fetchMock.mockReset()
  global.fetch = fetchMock
})

afterEach(() => {
  global.fetch = originalFetch
})

it('予定を作成すると日本時間の日時を変換して送り、再取得した予定を一覧に出す', async () => {
  fetchMock
    .mockResolvedValueOnce(eventList([]))
    .mockResolvedValueOnce({ ok: true, status: 201 })
    .mockResolvedValueOnce(eventList([event]))
  const { result } = renderHook(() => useSchedules(1))
  await waitFor(() => expect(result.current.loaded).toBe(true))

  act(() => result.current.openCreateDialog(new Date(2026, 11, 16)))
  expect(result.current.form.scheduled_at).toBe('2026-12-16T10:00')
  act(() => result.current.setForm(form => ({ ...form, company_name: event.company_name })))
  await act(() => result.current.saveSchedule())

  expect(fetchMock).toHaveBeenNthCalledWith(2, '/api/schedule', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      company_name: event.company_name,
      stage: event.stage,
      title: '',
      scheduled_at: event.scheduled_at,
      notes: '',
    }),
  })
  expect(fetchMock).toHaveBeenNthCalledWith(3, '/api/schedule')
  expect(result.current.dialogOpen).toBe(false)
  expect(result.current.events).toEqual([event])
})

it('予定を編集すると対象 ID に更新を送り、再取得した予定に差し替える', async () => {
  const updated = { ...event, notes: '面接前に資料を確認' }
  fetchMock
    .mockResolvedValueOnce(eventList([event]))
    .mockResolvedValueOnce({ ok: true })
    .mockResolvedValueOnce(eventList([updated]))
  const { result } = renderHook(() => useSchedules(1))
  await waitFor(() => expect(result.current.loaded).toBe(true))

  act(() => result.current.openEditDialog(event))
  act(() => result.current.setForm(form => ({ ...form, notes: updated.notes })))
  await act(() => result.current.saveSchedule())

  expect(fetchMock).toHaveBeenNthCalledWith(2, '/api/schedule/7', expect.objectContaining({
    method: 'PUT',
    body: JSON.stringify({
      company_name: event.company_name,
      stage: event.stage,
      title: '',
      scheduled_at: event.scheduled_at,
      notes: updated.notes,
    }),
  }))
  expect(result.current.events).toEqual([updated])
})

it.each([
  ['成功した', true, [], null],
  ['失敗した', false, [event], 'イベントを削除できませんでした。もう一度お試しください。'],
] as const)('削除が%sとき、一覧とエラー表示を更新する', async (_label, ok, events, error) => {
  fetchMock
    .mockResolvedValueOnce(eventList([event]))
    .mockResolvedValueOnce({ ok, status: ok ? 204 : 500 })
    .mockResolvedValueOnce(eventList([]))
  const { result } = renderHook(() => useSchedules(1))
  await waitFor(() => expect(result.current.loaded).toBe(true))

  act(() => result.current.requestDelete(event.id))
  expect(fetchMock).toHaveBeenCalledTimes(1)
  await act(() => result.current.confirmDelete())

  expect(fetchMock).toHaveBeenNthCalledWith(2, '/api/schedule/7', { method: 'DELETE' })
  expect(fetchMock).toHaveBeenCalledTimes(ok ? 3 : 2)
  expect(result.current.events).toEqual(events)
  expect(result.current.deleteError).toBe(error)
  expect(result.current.deleteTargetId).toBeNull()
})

/** @jest-environment jsdom */
import { fireEvent, render, screen, within } from '@testing-library/react'
import PageContent from '@/app/admin/user-score-recalculation/page-content'

jest.mock('@/lib/auth', () => ({
  authService: { getAdminFetchHeaders: () => ({}) },
}))

jest.mock('@/lib/admin/use-require-platform-admin', () => ({
  useRequirePlatformAdmin: () => true,
}))

const originalFetch = global.fetch

afterEach(() => {
  global.fetch = originalFetch
  window.localStorage.clear()
})

it('実行確認を閉じても送信せず、開始するとジョブを作成する', async () => {
  const preview = {
    calculation_version: 'v2',
    eligible_sessions: 3,
    unsupported_sessions: 0,
    estimated_llm_calls: 3,
    estimated_cost_usd: 0.01,
    cost_estimate_note: '',
    active_job: null,
  }
  const fetchMock = jest.fn()
    .mockResolvedValueOnce({ ok: true, json: async () => preview })
    .mockResolvedValueOnce({
      ok: true,
      json: async () => ({
        id: 7,
        calculation_version: 'v2',
        status: 'completed',
        total_sessions: 3,
        processed_sessions: 3,
        failed_sessions: 1,
        estimated_cost_usd: 0.01,
        last_error: 'no_scores',
      }),
    })
  global.fetch = fetchMock

  render(<PageContent />)
  const open = await screen.findByRole('button', { name: '再計算を開始' })
  fireEvent.click(open)
  const confirmation = screen.getByRole('dialog', { name: 'ユーザースコア再計算を開始しますか？' })
  expect(confirmation).toHaveAccessibleDescription(/3 セッションを再計算します/)
  fireEvent.click(within(confirmation).getByRole('button', { name: 'キャンセル' }))
  expect(fetchMock).toHaveBeenCalledTimes(1)

  fireEvent.click(open)
  fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '開始する' }))
  expect(await screen.findByRole('heading', { name: 'ジョブ #7 — 完了' })).toBeInTheDocument()
  expect(screen.getByText('直近の失敗: 採点できる回答がありませんでした')).toBeInTheDocument()
  expect(fetchMock).toHaveBeenCalledTimes(2)
  expect(fetchMock).toHaveBeenLastCalledWith('/api/admin/user-score-recalculation/jobs', expect.objectContaining({ method: 'POST' }))
})

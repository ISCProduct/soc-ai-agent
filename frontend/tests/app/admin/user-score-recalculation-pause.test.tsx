/**
 * @jest-environment jsdom
 */
/**
 * SOCAIAGENT-745: 一時停止を押した後に、実行中だった run の応答が届いても
 * 画面が「実行中」に戻らないこと。
 *
 * 否定のアサーションは waitFor では確かめられないので、run の応答を act 内で
 * 解決して反映を終わらせてから判定する。
 */
import { act, fireEvent, render, screen } from '@testing-library/react'
import PageContent from '@/app/admin/user-score-recalculation/page-content'

jest.mock('@/lib/auth', () => ({
  authService: { getAdminFetchHeaders: () => ({}) },
}))

jest.mock('@/lib/admin/use-require-platform-admin', () => ({
  useRequirePlatformAdmin: () => true,
}))

const originalFetch = global.fetch

function job(status: 'running' | 'paused') {
  return {
    id: 7,
    calculation_version: 'v1',
    status,
    total_sessions: 10,
    processed_sessions: 3,
    failed_sessions: 0,
    estimated_cost_usd: 0.01,
  }
}

function jsonResponse(body: unknown) {
  return { ok: true, status: 200, json: async () => body }
}

afterEach(() => {
  global.fetch = originalFetch
  window.localStorage.clear()
})

it('一時停止後に届いた run の応答で running に戻らない', async () => {
  window.localStorage.setItem('user-score-recalculation-job', '7')
  let resolveRun: (value: unknown) => void = () => {}
  global.fetch = jest.fn().mockImplementation((url: string, init?: RequestInit) => {
    const path = url.replace('/api/admin/user-score-recalculation/', '')
    if (path === 'preview') {
      return Promise.resolve(jsonResponse({
        calculation_version: 'v1',
        eligible_sessions: 10,
        unsupported_sessions: 0,
        estimated_llm_calls: 10,
        estimated_cost_usd: 0.01,
        cost_estimate_note: '',
        active_job: job('running'),
      }))
    }
    if (path === 'jobs/7/run') return new Promise((resolve) => { resolveRun = resolve })
    if (path === 'jobs/7/pause' || (path === 'jobs/7' && init?.method === 'GET')) {
      return Promise.resolve(jsonResponse(job('paused')))
    }
    throw new Error(`unexpected ${path}`)
  }) as jest.Mock

  render(<PageContent />)
  fireEvent.click(await screen.findByRole('button', { name: '一時停止' }))
  expect(await screen.findByRole('button', { name: '再開' })).toBeInTheDocument()

  await act(async () => {
    resolveRun(jsonResponse(job('running')))
  })

  expect(screen.getByRole('button', { name: '再開' })).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: '一時停止' })).not.toBeInTheDocument()
})

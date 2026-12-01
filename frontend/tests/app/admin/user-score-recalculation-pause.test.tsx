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

function job(status: 'running' | 'paused' | 'completed') {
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

function jsonResponse(body: unknown, status = 200) {
  return { ok: status < 400, status, json: async () => body }
}

afterEach(() => {
  global.fetch = originalFetch
  window.localStorage.clear()
})

type Pause = { pauseResponse: unknown; refetched: ReturnType<typeof job> }

/** run を保留したまま返す fetch を仕込み、run を resolve する関数を返す */
function mockFetch({ pauseResponse, refetched }: Pause): () => (value: unknown) => void {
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
    if (path === 'jobs/7/pause') return Promise.resolve(pauseResponse)
    if (path === 'jobs/7' && init?.method === 'GET') return Promise.resolve(jsonResponse(refetched))
    throw new Error(`unexpected ${path}`)
  }) as jest.Mock
  return () => resolveRun
}

it('一時停止後に届いた run の応答で running に戻らない', async () => {
  const getResolveRun = mockFetch({ pauseResponse: jsonResponse(job('paused')), refetched: job('paused') })

  render(<PageContent />)
  fireEvent.click(await screen.findByRole('button', { name: '一時停止' }))
  expect(await screen.findByRole('button', { name: '再開' })).toBeInTheDocument()

  await act(async () => {
    getResolveRun()(jsonResponse(job('running')))
  })

  expect(screen.getByRole('button', { name: '再開' })).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: '一時停止' })).not.toBeInTheDocument()
})

it('最終バッチの完了と一時停止が競合して pause が失敗しても、completed を表示する', async () => {
  const getResolveRun = mockFetch({
    pauseResponse: jsonResponse({ error: '実行中のジョブではありません' }, 409),
    refetched: job('completed'),
  })

  render(<PageContent />)
  fireEvent.click(await screen.findByRole('button', { name: '一時停止' }))
  expect(await screen.findByText('ジョブ #7 — 完了')).toBeInTheDocument()

  await act(async () => {
    getResolveRun()(jsonResponse(job('completed')))
  })

  expect(screen.queryByRole('button', { name: '一時停止' })).not.toBeInTheDocument()
  expect(screen.queryByText('実行中のジョブではありません')).not.toBeInTheDocument()
})

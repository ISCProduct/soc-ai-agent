/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/score-validation/page-content'

// SOCAIAGENT-541 / #2096: スコア精度検証の画面（4つのタブ）の取得・表示・操作を固定する。
// タブごとにファイルを分ける変更の前後で、画面の動きが変わらないことを確かめる。

let mockPlatformReady = true
jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace: jest.fn() }),
}))

jest.mock('@/lib/admin/use-require-platform-admin', () => ({
  useRequirePlatformAdmin: () => mockPlatformReady,
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
  },
}))

type Reply = { status: number; body?: unknown }
const originalFetch = global.fetch

function mockFetch(routes: Record<string, Reply | ((init?: RequestInit) => Reply)>) {
  const fetchMock = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    const method = (init?.method || 'GET').toUpperCase()
    const route = routes[`${method} ${url}`]
    if (!route) throw new Error(`想定外の呼び出し: ${method} ${url}`)
    const reply = typeof route === 'function' ? route(init) : route
    return { ok: reply.status >= 200 && reply.status < 300, status: reply.status, json: async () => reply.body }
  })
  global.fetch = fetchMock as unknown as typeof fetch
  return fetchMock
}

const CORRELATION = {
  rows: [
    { category: '論理性', score_band: '80-100', total_count: 10, pass_count: 7, pass_rate: 70, avg_score: 85.456 },
    { category: '協調性', score_band: '0-40', total_count: 4, pass_count: 0, pass_rate: 0, avg_score: 30 },
  ],
  top_correlated: ['論理性'],
  low_correlated: ['協調性'],
  total_samples: 14,
}

const VARIANTS = [
  { id: 1, experiment_name: 'exp-a', variant_name: 'control', description: '', traffic_ratio: 0.5, is_active: true, created_at: '2026-11-01T00:00:00Z' },
]

const HISTORY = [
  { id: 1, category: '論理性', version: 2, weight: 1.2, sample_count: 30, pass_rate: 60, correlation: 0.456, is_active: true, created_at: '2026-11-02T00:00:00Z' },
  { id: 2, category: '論理性', version: 1, weight: 1, sample_count: 20, pass_rate: 50, correlation: 0.3, is_active: false, created_at: '2026-10-01T00:00:00Z' },
]

async function openTab(name: string) {
  fireEvent.click(await screen.findByRole('tab', { name }))
}

describe('スコア精度検証の画面', () => {
  beforeEach(() => {
    mockPlatformReady = true
  })

  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  it('システム管理者の確認が済むまでは何も描かず、API も呼ばない', () => {
    mockPlatformReady = false
    const fetchMock = mockFetch({})
    const { container } = render(<PageContent />)
    expect(container).toBeEmptyDOMElement()
    expect(fetchMock).not.toHaveBeenCalled()
  })

  describe('相関分析', () => {
    it('管理者のメールつきで取得し、サンプル数・行・強度の印を出す', async () => {
      const fetchMock = mockFetch({ 'GET /api/admin/score-validation/correlation': { status: 200, body: CORRELATION } })
      render(<PageContent />)

      expect(await screen.findByText('総サンプル数: 14件')).toBeInTheDocument()
      expect(fetchMock.mock.calls[0][1]).toEqual({ headers: { 'X-Admin-Email': 'admin@example.com' } })
      const rows = screen.getAllByRole('row').slice(1)
      expect(rows[0]).toHaveTextContent('論理性')
      expect(rows[0]).toHaveTextContent('強い相関')
      expect(rows[0]).toHaveTextContent('85.46')
      expect(rows[1]).toHaveTextContent('ほぼ無相関')
    })

    it('行が無ければ、計算できるデータが無いことを出す。取得に失敗したら知らせる', async () => {
      mockFetch({ 'GET /api/admin/score-validation/correlation': { status: 200, body: { ...CORRELATION, rows: [] } } })
      const { unmount } = render(<PageContent />)
      expect(await screen.findByText(/相関を計算できるデータがまだありません/)).toBeInTheDocument()
      unmount()

      mockFetch({ 'GET /api/admin/score-validation/correlation': { status: 500 } })
      render(<PageContent />)
      expect(await screen.findByText('相関データの取得に失敗しました')).toBeInTheDocument()
    })
  })

  describe('フェーズ別メトリクス', () => {
    it('フェーズごとの行を出す。無ければ「データがありません」、失敗は知らせる', async () => {
      mockFetch({
        'GET /api/admin/score-validation/correlation': { status: 200, body: CORRELATION },
        'GET /api/admin/score-validation/phase-metrics': { status: 200, body: { phases: [{ phase_name: '自己分析', session_count: 12, avg_completion: 80, pass_count: 9, pass_rate: 75 }], overall_pass_rate: 75 } },
      })
      const { unmount } = render(<PageContent />)
      await openTab('フェーズ別メトリクス')
      expect(await screen.findByText('自己分析')).toBeInTheDocument()
      unmount()

      mockFetch({
        'GET /api/admin/score-validation/correlation': { status: 200, body: CORRELATION },
        'GET /api/admin/score-validation/phase-metrics': { status: 200, body: { phases: [], overall_pass_rate: 0 } },
      })
      const second = render(<PageContent />)
      await openTab('フェーズ別メトリクス')
      expect(await screen.findByText('データがありません')).toBeInTheDocument()
      second.unmount()

      mockFetch({
        'GET /api/admin/score-validation/correlation': { status: 200, body: CORRELATION },
        'GET /api/admin/score-validation/phase-metrics': { status: 500 },
      })
      render(<PageContent />)
      await openTab('フェーズ別メトリクス')
      expect(await screen.findByText('フェーズ別メトリクスの取得に失敗しました')).toBeInTheDocument()
    })
  })

  describe('A/Bテスト管理', () => {
    it('バリアントの一覧を出し、選んだ実験の結果を取得する', async () => {
      const fetchMock = mockFetch({
        'GET /api/admin/score-validation/correlation': { status: 200, body: CORRELATION },
        'GET /api/admin/score-validation/variants': { status: 200, body: { experiments: VARIANTS } },
        'GET /api/admin/score-validation/variants/results?experiment=exp-a': { status: 200, body: { results: [{ variant_name: 'control', sample_count: 8, avg_score: 70.5, pass_rate: 50 }] } },
      })
      render(<PageContent />)
      await openTab('A/Bテスト管理')

      const row = (await screen.findByText('exp-a')).closest('tr') as HTMLElement
      expect(row).toHaveTextContent('control')
      expect(row).toHaveTextContent('有効')
      fireEvent.click(within(row).getByRole('button'))
      await waitFor(() => expect(fetchMock.mock.calls.map((c) => String(c[0]))).toContain('/api/admin/score-validation/variants/results?experiment=exp-a'))
      expect(await screen.findByText('70.50')).toBeInTheDocument()
    })

    it('バリアントを作ると、入力した内容（比率は数値）を送り、一覧を取り直す', async () => {
      let created: unknown
      const fetchMock = mockFetch({
        'GET /api/admin/score-validation/correlation': { status: 200, body: CORRELATION },
        'GET /api/admin/score-validation/variants': { status: 200, body: { experiments: [] } },
        'POST /api/admin/score-validation/variants': (init) => {
          created = JSON.parse(String(init?.body))
          return { status: 201, body: {} }
        },
      })
      render(<PageContent />)
      await openTab('A/Bテスト管理')
      expect(await screen.findByText('バリアントがありません')).toBeInTheDocument()

      fireEvent.click(screen.getByRole('button', { name: 'バリアント作成' }))
      const dialog = await screen.findByRole('dialog')
      const create = within(dialog).getByRole('button', { name: '作成' })
      expect(create).toBeDisabled()
      fireEvent.change(within(dialog).getByLabelText(/実験名/), { target: { value: 'exp-b' } })
      fireEvent.change(within(dialog).getByLabelText(/バリアント名/), { target: { value: 'treatment' } })
      fireEvent.change(within(dialog).getByLabelText(/トラフィック比率/), { target: { value: '0.25' } })
      fireEvent.click(create)

      await waitFor(() => expect(created).toEqual({ experiment_name: 'exp-b', variant_name: 'treatment', description: '', traffic_ratio: 0.25 }))
      await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
      expect(fetchMock.mock.calls.filter((c) => String(c[0]) === '/api/admin/score-validation/variants' && !c[1]?.method)).toHaveLength(2)
    })

    it('バリアントの作成に失敗したら知らせる', async () => {
      mockFetch({
        'GET /api/admin/score-validation/correlation': { status: 200, body: CORRELATION },
        'GET /api/admin/score-validation/variants': { status: 200, body: { experiments: [] } },
        'POST /api/admin/score-validation/variants': { status: 500 },
      })
      render(<PageContent />)
      await openTab('A/Bテスト管理')
      fireEvent.click(await screen.findByRole('button', { name: 'バリアント作成' }))
      const dialog = await screen.findByRole('dialog')
      fireEvent.change(within(dialog).getByLabelText(/実験名/), { target: { value: 'exp-b' } })
      fireEvent.change(within(dialog).getByLabelText(/バリアント名/), { target: { value: 'treatment' } })
      fireEvent.click(within(dialog).getByRole('button', { name: '作成' }))
      expect(await screen.findByText('作成に失敗しました')).toBeInTheDocument()
    })
  })

  describe('キャリブレーション', () => {
    it('履歴をバージョンごとにまとめて出し、適用中の版に印を付ける', async () => {
      mockFetch({
        'GET /api/admin/score-validation/correlation': { status: 200, body: CORRELATION },
        'GET /api/admin/score-validation/calibration/history': { status: 200, body: { history: HISTORY } },
      })
      render(<PageContent />)
      await openTab('キャリブレーション')
      expect(await screen.findByText('バージョン 2')).toBeInTheDocument()
      expect(screen.getByText('バージョン 1')).toBeInTheDocument()
      expect(screen.getByText('適用中')).toBeInTheDocument()
      expect(screen.getByText('旧バージョン')).toBeInTheDocument()
      expect(screen.getByText('0.456')).toBeInTheDocument()
    })

    it('実行すると、POST して成功を知らせ、履歴を取り直す。失敗はサーバーの文言を出す', async () => {
      const fetchMock = mockFetch({
        'GET /api/admin/score-validation/correlation': { status: 200, body: CORRELATION },
        'GET /api/admin/score-validation/calibration/history': { status: 200, body: { history: [] } },
        'POST /api/admin/score-validation/calibration/run': { status: 200, body: {} },
      })
      const { unmount } = render(<PageContent />)
      await openTab('キャリブレーション')
      expect(await screen.findByText('実行履歴がありません')).toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: /キャリブレーション(を)?実行/ }))
      expect(await screen.findByText('キャリブレーションを実行しました')).toBeInTheDocument()
      expect(fetchMock.mock.calls.filter((c) => String(c[0]) === '/api/admin/score-validation/calibration/history')).toHaveLength(2)
      unmount()

      mockFetch({
        'GET /api/admin/score-validation/correlation': { status: 200, body: CORRELATION },
        'GET /api/admin/score-validation/calibration/history': { status: 200, body: { history: [] } },
        'POST /api/admin/score-validation/calibration/run': { status: 400, body: { error: 'サンプルが足りません' } },
      })
      render(<PageContent />)
      await openTab('キャリブレーション')
      fireEvent.click(await screen.findByRole('button', { name: /キャリブレーション(を)?実行/ }))
      expect(await screen.findByText('サンプルが足りません')).toBeInTheDocument()
    })
  })
})

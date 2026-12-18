/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/score-validation/page-content'
import { CorrelationTab } from '@/app/admin/score-validation/components/CorrelationTab'
import { PhaseMetricsTab } from '@/app/admin/score-validation/components/PhaseMetricsTab'

// SOCAIAGENT-814〜818: スコア精度検証の画面で、取得の失敗を空の表示と分け、エラーと再読み込みを出す。
// A/B テストでは、選び直す前に投げた結果の取得の応答で、今の実験の結果を上書きしない。

jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace: jest.fn() }),
}))

jest.mock('@/lib/admin/use-require-platform-admin', () => ({
  useRequirePlatformAdmin: () => true,
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
  },
}))

type Reply = { status: number; body?: unknown }
type Route = Reply | (() => Reply | Promise<Reply>)
const originalFetch = global.fetch

/** URL ごとの応答。配列なら、呼ばれた順に1つずつ返す（最後のものは繰り返す） */
function mockFetch(routes: Record<string, Route | Route[]>) {
  const seen: Record<string, number> = {}
  const fetchMock = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
    const url = String(input)
    const entry = routes[url]
    if (!entry) throw new Error(`想定外の呼び出し: ${url}`)
    const list = Array.isArray(entry) ? entry : [entry]
    const n = seen[url] ?? 0
    seen[url] = n + 1
    const route = list[Math.min(n, list.length - 1)]
    const reply = typeof route === 'function' ? await route() : route
    return { ok: reply.status >= 200 && reply.status < 300, status: reply.status, json: async () => reply.body }
  })
  global.fetch = fetchMock as unknown as typeof fetch
  return fetchMock
}

/** 後から応答を返せる取得 */
function deferred() {
  let resolve!: (r: Reply) => void
  const promise = new Promise<Reply>((r) => { resolve = r })
  return { route: () => promise, resolve }
}

const CORRELATION_URL = '/api/admin/score-validation/correlation'
const CORRELATION = {
  rows: [{ category: '論理性', score_band: '80-100', total_count: 10, pass_count: 7, pass_rate: 70, avg_score: 85 }],
  top_correlated: ['論理性'],
  low_correlated: [],
  total_samples: 10,
}
const VARIANTS_URL = '/api/admin/score-validation/variants'
const VARIANTS = [
  { id: 1, experiment_name: 'exp-a', variant_name: 'control', description: '', traffic_ratio: 0.5, is_active: true, created_at: '2026-11-01T00:00:00Z' },
  { id: 2, experiment_name: 'exp-b', variant_name: 'treatment', description: '', traffic_ratio: 0.5, is_active: true, created_at: '2026-11-01T00:00:00Z' },
]
const resultsUrl = (exp: string) => `/api/admin/score-validation/variants/results?experiment=${exp}`
const result = (variant_name: string, avg_score: number) => ({ results: [{ variant_name, sample_count: 5, avg_score, pass_rate: 40 }] })

async function openTab(name: string) {
  fireEvent.click(await screen.findByRole('tab', { name }))
}

async function showResults(exp: string) {
  const row = (await screen.findByText(exp)).closest('tr') as HTMLElement
  fireEvent.click(within(row).getByRole('button', { name: '結果確認' }))
}

afterEach(() => {
  global.fetch = originalFetch
})

describe('相関分析・フェーズ別メトリクスの取得の失敗（SOCAIAGENT-817・818）', () => {
  it('相関の取得に失敗したら、エラーと再読み込みを出し、押して成功したら表を出す', async () => {
    const fetchMock = mockFetch({ [CORRELATION_URL]: [{ status: 500 }, { status: 200, body: CORRELATION }] })
    render(<PageContent />)

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('相関データの取得に失敗しました')
    fireEvent.click(within(alert).getByRole('button', { name: '再読み込み' }))

    expect(await screen.findByText('総サンプル数: 10件')).toBeInTheDocument()
    expect(screen.queryByText('相関データの取得に失敗しました')).not.toBeInTheDocument()
    expect(fetchMock.mock.calls.filter((c) => String(c[0]) === CORRELATION_URL)).toHaveLength(2)
  })

  it('フェーズ別の取得に失敗したら、エラーと再読み込みを出し、押して成功したら指標を出す', async () => {
    mockFetch({
      [CORRELATION_URL]: { status: 200, body: CORRELATION },
      '/api/admin/score-validation/phase-metrics': [
        { status: 500 },
        { status: 200, body: { phases: [{ phase_name: '自己分析', session_count: 3, avg_completion: 80, pass_count: 2, pass_rate: 66 }], overall_pass_rate: 66 } },
      ],
    })
    render(<PageContent />)
    await openTab('フェーズ別メトリクス')

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('フェーズ別メトリクスの取得に失敗しました')
    fireEvent.click(within(alert).getByRole('button', { name: '再読み込み' }))

    expect(await screen.findByText('自己分析')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})

describe('A/B テストの実験の結果（SOCAIAGENT-814・815）', () => {
  it('結果の取得に失敗したら、「結果データがありません」ではなくエラーと再読み込みを出す', async () => {
    mockFetch({
      [CORRELATION_URL]: { status: 200, body: CORRELATION },
      [VARIANTS_URL]: { status: 200, body: { experiments: VARIANTS } },
      [resultsUrl('exp-a')]: [{ status: 500 }, { status: 200, body: result('control', 61.5) }],
    })
    render(<PageContent />)
    await openTab('A/Bテスト管理')
    await showResults('exp-a')

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('実験結果の取得に失敗しました')
    expect(screen.queryByText('結果データがありません')).not.toBeInTheDocument()

    fireEvent.click(within(alert).getByRole('button', { name: '再読み込み' }))
    expect(await screen.findByText('61.50')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('結果が0件のときだけ、「結果データがありません」を出す', async () => {
    mockFetch({
      [CORRELATION_URL]: { status: 200, body: CORRELATION },
      [VARIANTS_URL]: { status: 200, body: { experiments: VARIANTS } },
      [resultsUrl('exp-a')]: { status: 200, body: { results: [] } },
    })
    render(<PageContent />)
    await openTab('A/Bテスト管理')
    await showResults('exp-a')
    expect(await screen.findByText('結果データがありません')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('A の取得中に B を選び、B の後に A の応答が届いても、B の結果のまま変わらない', async () => {
    const a = deferred()
    mockFetch({
      [CORRELATION_URL]: { status: 200, body: CORRELATION },
      [VARIANTS_URL]: { status: 200, body: { experiments: VARIANTS } },
      [resultsUrl('exp-a')]: a.route,
      [resultsUrl('exp-b')]: { status: 200, body: result('treatment', 77.25) },
    })
    render(<PageContent />)
    await openTab('A/Bテスト管理')
    await showResults('exp-a')
    await showResults('exp-b')

    expect(await screen.findByText('77.25')).toBeInTheDocument()
    await act(async () => {
      a.resolve({ status: 200, body: result('control', 11.11) })
      await a.route()
    })

    expect(screen.getByText('実験結果: exp-b')).toBeInTheDocument()
    expect(screen.getByText('77.25')).toBeInTheDocument()
    expect(screen.queryByText('11.11')).not.toBeInTheDocument()
  })

  it('A の結果が出ている状態で B を選ぶと、B の応答が届くまで A の結果を出さず読み込み中を出す', async () => {
    const b = deferred()
    mockFetch({
      [CORRELATION_URL]: { status: 200, body: CORRELATION },
      [VARIANTS_URL]: { status: 200, body: { experiments: VARIANTS } },
      [resultsUrl('exp-a')]: { status: 200, body: result('control', 11.11) },
      [resultsUrl('exp-b')]: b.route,
    })
    render(<PageContent />)
    await openTab('A/Bテスト管理')
    await showResults('exp-a')
    expect(await screen.findByText('11.11')).toBeInTheDocument()

    await showResults('exp-b')
    expect(screen.getByText('実験結果: exp-b')).toBeInTheDocument()
    expect(screen.queryByText('11.11')).not.toBeInTheDocument()
    expect(screen.getByRole('status', { name: '実験結果を読み込み中' })).toBeInTheDocument()

    await act(async () => {
      b.resolve({ status: 200, body: result('treatment', 77.25) })
      await b.route()
    })
    expect(await screen.findByText('77.25')).toBeInTheDocument()
  })
})

describe('キャリブレーションの履歴の取得の失敗（SOCAIAGENT-816）', () => {
  it('履歴の取得に失敗したら、「実行履歴がありません」ではなくエラーと再読み込みを出す。押して0件なら空の表示を出す', async () => {
    mockFetch({
      [CORRELATION_URL]: { status: 200, body: CORRELATION },
      '/api/admin/score-validation/calibration/history': [{ status: 500 }, { status: 200, body: { history: [] } }],
    })
    render(<PageContent />)
    await openTab('キャリブレーション')

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('キャリブレーション履歴の取得に失敗しました')
    expect(screen.queryByText('実行履歴がありません')).not.toBeInTheDocument()

    fireEvent.click(within(alert).getByRole('button', { name: '再読み込み' }))
    expect(await screen.findByText('実行履歴がありません')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())
  })
})

// SOCAIAGENT-839: 相関・フェーズ別でも、最後に出した取得の応答だけを使う（A/B テストのタブと同じ）。
// 取得の条件（headers）が変わったら取り直し、前の取得の応答が後から届いても上書きしない。
// アンマウントのときも同じ後片付け（effect の cleanup）で応答を捨てるが、React 18 はアンマウント後の更新に
// 警告を出さず、テストでは見分けられないため、条件が変わったときのテストで確かめる
describe('相関分析・フェーズ別メトリクスの古い応答（SOCAIAGENT-839）', () => {
  const PHASE_URL = '/api/admin/score-validation/phase-metrics'
  const phases = (phase_name: string) => ({
    phases: [{ phase_name, session_count: 3, avg_completion: 80, pass_count: 2, pass_rate: 66 }],
    overall_pass_rate: 66,
  })
  const HEADERS_A = { 'X-Admin-Email': 'a@example.com' }
  const HEADERS_B = { 'X-Admin-Email': 'b@example.com' }

  it('相関：条件が変わる前の取得の応答が後から届いても、最後の取得の結果のまま変わらない', async () => {
    const first = deferred()
    const second = deferred()
    mockFetch({ [CORRELATION_URL]: [first.route, second.route] })
    const { rerender } = render(<CorrelationTab headers={HEADERS_A} />)
    rerender(<CorrelationTab headers={HEADERS_B} />)

    await act(async () => { second.resolve({ status: 200, body: { ...CORRELATION, total_samples: 20 } }) })
    expect(await screen.findByText('総サンプル数: 20件')).toBeInTheDocument()

    await act(async () => { first.resolve({ status: 200, body: CORRELATION }) })
    expect(screen.getByText('総サンプル数: 20件')).toBeInTheDocument()
    expect(screen.queryByText('総サンプル数: 10件')).not.toBeInTheDocument()
  })

  it('相関：前の取得が後から失敗しても、最後の取得の結果を消してエラーにしない', async () => {
    const first = deferred()
    const second = deferred()
    mockFetch({ [CORRELATION_URL]: [first.route, second.route] })
    const { rerender } = render(<CorrelationTab headers={HEADERS_A} />)
    rerender(<CorrelationTab headers={HEADERS_B} />)

    await act(async () => { second.resolve({ status: 200, body: CORRELATION }) })
    expect(await screen.findByText('総サンプル数: 10件')).toBeInTheDocument()

    await act(async () => { first.resolve({ status: 500 }) })
    expect(screen.getByText('総サンプル数: 10件')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('相関：最後の取得が終わるまでは、前の取得が終わっても読み込み中のまま', async () => {
    const first = deferred()
    const second = deferred()
    mockFetch({ [CORRELATION_URL]: [first.route, second.route] })
    const { rerender } = render(<CorrelationTab headers={HEADERS_A} />)
    rerender(<CorrelationTab headers={HEADERS_B} />)

    await act(async () => { first.resolve({ status: 200, body: CORRELATION }) })
    expect(screen.getByRole('status', { name: '相関データを読み込み中' })).toBeInTheDocument()
    expect(screen.queryByText('総サンプル数: 10件')).not.toBeInTheDocument()

    await act(async () => { second.resolve({ status: 200, body: { ...CORRELATION, total_samples: 20 } }) })
    expect(await screen.findByText('総サンプル数: 20件')).toBeInTheDocument()
  })

  it('フェーズ別：条件が変わる前の取得の応答が後から届いても、最後の取得の結果のまま変わらない', async () => {
    const first = deferred()
    const second = deferred()
    mockFetch({ [PHASE_URL]: [first.route, second.route] })
    const { rerender } = render(<PhaseMetricsTab headers={HEADERS_A} />)
    rerender(<PhaseMetricsTab headers={HEADERS_B} />)

    await act(async () => { second.resolve({ status: 200, body: phases('面接') }) })
    expect(await screen.findByText('面接')).toBeInTheDocument()

    await act(async () => { first.resolve({ status: 200, body: phases('自己分析') }) })
    expect(screen.getByText('面接')).toBeInTheDocument()
    expect(screen.queryByText('自己分析')).not.toBeInTheDocument()
  })

  it('フェーズ別：前の取得が後から失敗しても、最後の取得の結果を消してエラーにしない', async () => {
    const first = deferred()
    const second = deferred()
    mockFetch({ [PHASE_URL]: [first.route, second.route] })
    const { rerender } = render(<PhaseMetricsTab headers={HEADERS_A} />)
    rerender(<PhaseMetricsTab headers={HEADERS_B} />)

    await act(async () => { second.resolve({ status: 200, body: phases('面接') }) })
    expect(await screen.findByText('面接')).toBeInTheDocument()

    await act(async () => { first.resolve({ status: 500 }) })
    expect(screen.getByText('面接')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})

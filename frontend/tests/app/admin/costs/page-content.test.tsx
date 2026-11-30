/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/costs/page-content'

// SOCAIAGENT-546 / #2089: API コストモニタリングの画面（集計の表示・グラフと表の空・エラーの分岐）を確かめる

let mockPlatformReady = true
jest.mock('@/lib/admin/use-require-platform-admin', () => ({
  useRequirePlatformAdmin: () => mockPlatformReady,
}))

let mockStoredUser: { is_admin: boolean; email: string } | null = { is_admin: true, email: 'admin@example.com' }
jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => mockStoredUser,
    getAdminFetchHeaders: () => ({}),
  },
}))

// グラフは next/dynamic（ssr: false）で読む。テストでは本物の部品をそのまま同期で描く
jest.mock('next/dynamic', () => () => require('@/app/admin/costs/cost-bar-chart').default)

// recharts の ResponsiveContainer は jsdom では大きさが 0 になり、中身を描かない。描画の有無だけ分かれば十分
jest.mock('recharts', () => {
  const actual = jest.requireActual('recharts')
  return {
    ...actual,
    ResponsiveContainer: ({ children }: { children: React.ReactNode }) => <div data-testid="cost-chart">{children}</div>,
  }
})

type Responses = Partial<Record<'summary' | 'daily' | 'monthly' | 'breakdown', { status?: number; body: string }>>

const SUMMARY = {
  current_month_cost_usd: 61.5,
  model_breakdown: [
    { model: 'gpt-4o', total_cost_usd: 12.3456, total_tokens: 120000, call_count: 300 },
    { model: 'gpt-4o-transcribe', total_cost_usd: 1.5, total_tokens: 0, call_count: 20, price_basis: 'estimated' },
  ],
  company_search: { month: '2026-11', count: 1900, limit: 2000, remaining: 100, enforce: false, exceeded: false },
  realtime: {
    current_month_cost_usd: 3.25,
    active_connections: 2,
    user_breakdown: [
      { user_id: 42, total_cost_usd: 1.2, total_duration_seconds: 600, session_count: 3, total_input_audio_tokens: 100, total_output_audio_tokens: 200, total_input_text_tokens: 0, total_output_text_tokens: 0 },
    ],
  },
}

const DAILY = {
  daily: [
    { date: '2026-11-28', total_cost_usd: 1.25, total_tokens: 1000, call_count: 10 },
    { date: '2026-11-29', total_cost_usd: 2.5, total_tokens: 2000, call_count: 20 },
  ],
  realtime_daily: [
    { date: '2026-11-29', total_cost_usd: 0.75, total_duration_seconds: 300, session_count: 1, user_count: 1, total_input_audio_tokens: 1, total_output_audio_tokens: 2, total_input_text_tokens: 3, total_output_text_tokens: 4 },
  ],
}

const MONTHLY = { monthly: [{ month: '2026-11', total_cost_usd: 30.1234, total_tokens: 50000, call_count: 400 }] }

const BREAKDOWN = {
  breakdown: [{ key: 'interview', total_cost_usd: 4.5, total_tokens: 9000, call_count: 90, avg_latency_ms: 812.6, cache_hit_count: 7 }],
}

const ok = (body: unknown) => ({ body: JSON.stringify(body) })

const originalFetch = global.fetch

function mockFetch(responses: Responses = {}) {
  const pick = (key: keyof Responses, fallback: { status?: number; body: string }) => responses[key] ?? fallback
  const fetchMock = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
    const url = String(input)
    let res: { status?: number; body: string }
    if (url.startsWith('/api/admin/ai-budgets')) res = ok({ settings: [], total: 0 })
    else if (url.startsWith('/api/admin/costs/daily')) res = pick('daily', ok(DAILY))
    else if (url.startsWith('/api/admin/costs/monthly')) res = pick('monthly', ok(MONTHLY))
    else if (url.startsWith('/api/admin/costs/breakdown')) res = pick('breakdown', ok(BREAKDOWN))
    else if (url === '/api/admin/costs') res = pick('summary', ok(SUMMARY))
    else throw new Error(`想定外の URL: ${url}`)
    const status = res.status ?? 200
    return { ok: status >= 200 && status < 300, status, text: async () => res.body }
  })
  global.fetch = fetchMock as unknown as typeof fetch
  return fetchMock
}

function costCalls(fetchMock: jest.Mock): string[] {
  return fetchMock.mock.calls.map((c) => String(c[0])).filter((url) => url.startsWith('/api/admin/costs'))
}

/** 見出し（CardTitle）を含むカードの中を探す */
function card(title: string | RegExp): HTMLElement {
  const heading = screen.getByText(title)
  const el = heading.closest('[data-slot="card"]') as HTMLElement | null
  if (!el) throw new Error(`カードが見つからない: ${String(title)}`)
  return el
}

describe('API コストモニタリングの画面', () => {
  beforeEach(() => {
    mockPlatformReady = true
    mockStoredUser = { is_admin: true, email: 'admin@example.com' }
  })

  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  it('4つの API を管理者のメールつきで呼び、今月の合計・過去30日の合計とコール数を出す', async () => {
    const fetchMock = mockFetch()
    render(<PageContent />)

    expect(await screen.findByText('$61.5000')).toBeInTheDocument()
    expect(costCalls(fetchMock).sort()).toEqual([
      '/api/admin/costs',
      '/api/admin/costs/breakdown?by=feature&days=30',
      '/api/admin/costs/daily?days=30',
      '/api/admin/costs/monthly?months=12',
    ])
    for (const call of fetchMock.mock.calls.filter((c) => String(c[0]).startsWith('/api/admin/costs'))) {
      expect(call[1]).toEqual({ headers: { 'X-Admin-Email': 'admin@example.com' } })
    }
    // 50ドルを超えたら赤
    expect(screen.getByText('$61.5000')).toHaveClass('text-destructive')
    // 過去30日：1.25 + 2.5、コール数 10 + 20
    expect(screen.getByText('$3.7500')).toBeInTheDocument()
    expect(screen.getByText('過去30日 APIコール数').parentElement).toHaveTextContent('30')
    // Realtime と企業 Search（残り 200 未満は注意の色、観察モードの印）
    expect(screen.getByText('$3.2500')).toBeInTheDocument()
    expect(screen.getByText('active: 2')).toBeInTheDocument()
    expect(screen.getByText('残 100 (observe)')).toBeInTheDocument()
  })

  it.each([
    [10, 'text-emerald-600'],
    [25, 'text-amber-600'],
    [50.01, 'text-destructive'],
  ])('今月の合計が %p ドルなら、色は %s', async (cost, className) => {
    mockFetch({ summary: ok({ ...SUMMARY, current_month_cost_usd: cost }) })
    render(<PageContent />)
    expect(await screen.findByText(`$${cost.toFixed(4)}`)).toHaveClass(className)
  })

  it('日次・月次・Realtime の表は新しい順に並べ、グラフも描く', async () => {
    mockFetch()
    render(<PageContent />)
    await screen.findByText('$61.5000')

    const dailyRows = within(card('日次コスト推移')).getAllByRole('row').slice(1)
    expect(dailyRows.map((r) => within(r).getAllByRole('cell')[0].textContent)).toEqual(['2026-11-29', '2026-11-28'])
    expect(dailyRows[0]).toHaveTextContent('$2.500000')
    expect(within(card('日次コスト推移')).getByTestId('cost-chart')).toBeInTheDocument()

    expect(within(card('月次コスト推移（過去12ヶ月）')).getByText('$30.1234')).toBeInTheDocument()

    const realtime = card(/Realtime 利用状況/)
    expect(realtime).toHaveTextContent('過去30日合計: $0.7500')
    // 秒は分にして出す（300秒 → 5.0分）
    expect(within(realtime).getAllByRole('row')[1]).toHaveTextContent('5.0')

    const users = card('Realtime ユーザー別利用（過去30日）')
    expect(within(users).getAllByRole('row')[1]).toHaveTextContent('42')
    expect(within(users).getAllByRole('row')[1]).toHaveTextContent('10.0')
  })

  it('利用量の内訳とモデル別の内訳を出す。推定の単価には印を付ける', async () => {
    mockFetch()
    render(<PageContent />)
    await screen.findByText('$61.5000')

    const breakdown = card('AI利用量の内訳（過去30日）')
    expect(within(breakdown).getByRole('columnheader', { name: '機能別' })).toBeInTheDocument()
    expect(within(breakdown).getByText('interview')).toBeInTheDocument()
    // 平均レイテンシは四捨五入して ms を付ける
    expect(within(breakdown).getByText('813 ms')).toBeInTheDocument()

    const models = card('モデル別コスト内訳（過去30日）')
    expect(within(models).getByText('gpt-4o')).toBeInTheDocument()
    expect(within(models).getByText('$12.3456')).toBeInTheDocument()
    expect(within(models).getByText('推定単価')).toBeInTheDocument()
  })

  it('データが無いときは、グラフ・表・内訳のどれにも「データなし」を出す', async () => {
    mockFetch({
      // 読み込む前も「データなし」なので、読み込み終わったことを企業 Search の残りで見分ける
      summary: ok({ current_month_cost_usd: 0, model_breakdown: [], company_search: { month: '2026-11', count: 0, limit: 2000, remaining: 2000, enforce: true, exceeded: false } }),
      daily: ok({ daily: [], realtime_daily: [] }),
      monthly: ok({ monthly: [] }),
      breakdown: ok({ breakdown: [] }),
    })
    render(<PageContent />)
    expect(await screen.findByText('残 2000')).toBeInTheDocument()

    // 日次：グラフと表の2つ、月次：グラフと表の2つ、Realtime：グラフ
    expect(within(card('日次コスト推移')).getAllByText('データなし')).toHaveLength(2)
    expect(within(card('月次コスト推移（過去12ヶ月）')).getAllByText('データなし')).toHaveLength(2)
    expect(within(card(/Realtime 利用状況/)).getAllByText('データなし')).toHaveLength(1)
    expect(within(card('AI利用量の内訳（過去30日）')).getByText('データなし')).toBeInTheDocument()
    expect(within(card('モデル別コスト内訳（過去30日）')).getByText('データなし')).toBeInTheDocument()
    expect(screen.queryByTestId('cost-chart')).not.toBeInTheDocument()
  })

  it('企業 Search の集計が無いときは、上限を既定の 2000 として、残りは「—」にする', async () => {
    mockFetch({ summary: ok({ current_month_cost_usd: 1, model_breakdown: [] }) })
    render(<PageContent />)
    expect(await screen.findByText('$1.0000')).toBeInTheDocument()
    expect(screen.getByText('残 —')).toBeInTheDocument()
    expect(screen.getByText('企業 Search 今月').parentElement).toHaveTextContent('/ 2,000')
  })

  it('どれかの API がエラーを返したら、その文言を出し、集計は出さない。「閉じる」で消せる', async () => {
    mockFetch({ breakdown: { status: 500, body: JSON.stringify({ error: '内訳の集計に失敗しました' }) } })
    render(<PageContent />)

    expect(await screen.findByText('内訳の集計に失敗しました')).toBeInTheDocument()
    expect(screen.queryByText('$61.5000')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '閉じる' }))
    expect(screen.queryByText('内訳の集計に失敗しました')).not.toBeInTheDocument()
  })

  it.each([
    ['空の応答（200）', { status: 200, body: '' }, 'サーバーから空の応答が返りました'],
    ['空の応答（502）', { status: 502, body: '  ' }, 'コストの取得に失敗しました (502)'],
    ['JSON でない応答', { status: 500, body: '<html>Internal Server Error</html>' }, 'コストの取得に失敗しました (500)'],
  ])('%s のときは、分かる文言で失敗を知らせる', async (_label, summary, message) => {
    mockFetch({ summary })
    render(<PageContent />)
    expect(await screen.findByText(message)).toBeInTheDocument()
  })

  it('期間（7日）と内訳の軸（推論先別）を切り替えると、その条件で取り直す', async () => {
    const fetchMock = mockFetch()
    render(<PageContent />)
    await screen.findByText('$61.5000')

    fireEvent.click(screen.getByRole('button', { name: '7日' }))
    await waitFor(() => expect(costCalls(fetchMock)).toContain('/api/admin/costs/daily?days=7'))
    expect(costCalls(fetchMock)).toContain('/api/admin/costs/breakdown?by=feature&days=7')
    expect(await screen.findByText('AI利用量の内訳（過去7日）')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '推論先別' }))
    await waitFor(() => expect(costCalls(fetchMock)).toContain('/api/admin/costs/breakdown?by=provider&days=7'))
    expect(await screen.findByRole('columnheader', { name: '推論先別' })).toBeInTheDocument()
  })

  it('システム管理者の確認が済むまでは、何も描かず、コストの API も呼ばない', () => {
    mockPlatformReady = false
    const fetchMock = mockFetch()
    const { container } = render(<PageContent />)
    expect(container).toBeEmptyDOMElement()
    expect(costCalls(fetchMock)).toEqual([])
  })
})

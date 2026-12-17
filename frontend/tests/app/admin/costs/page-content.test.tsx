/**
 * @jest-environment jsdom
 */
import type { ReactNode } from 'react'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { createTheme } from '@mui/material'
import PageContent from '@/app/admin/costs/page-content'

// KPI の値の色（MUI の既定のテーマ。黄は白地でのコントラストのため warning.dark）
const PALETTE = createTheme().palette
const GREEN = PALETTE.success.main
const YELLOW = PALETTE.warning.dark
const RED = PALETTE.error.main

// SOCAIAGENT-546 / #2089: API コストモニタリングの画面（集計の表示・グラフと表の空・エラーの分岐）を確かめる

let mockPlatformReady = true
jest.mock('@/lib/admin/use-require-platform-admin', () => ({
  useRequirePlatformAdmin: () => mockPlatformReady,
}))

let mockStoredUser: { is_admin: boolean; email: string } | null = { is_admin: true, email: 'admin@example.com' }
jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => mockStoredUser,
    // 子の AIBudgetSettings（AI 利用上限の設定）が使う
    getAdminFetchHeaders: () => ({}),
  },
}))

// グラフは next/dynamic（ssr: false）で読む。テストではコストのグラフの部品だけを同期で描き、
// ほかの dynamic() が入ったら、黙って差し替えずにここで落とす
jest.mock('next/dynamic', () => (loader: () => unknown) => {
  if (String(loader).includes('cost-bar-chart')) return require('@/app/admin/costs/cost-bar-chart').default
  throw new Error(`このテストで想定していない dynamic(): ${String(loader)}`)
})

// recharts は jsdom では大きさが 0 になり中身を描かない。グラフに渡したデータの並びだけを印にする
jest.mock('recharts', () => {
  const actual = jest.requireActual('recharts')
  return {
    ...actual,
    ResponsiveContainer: ({ children }: { children: ReactNode }) => <>{children}</>,
    BarChart: ({ data }: { data: { date?: string; month?: string }[] }) => (
      <div data-testid="cost-chart" data-rows={data.length} data-labels={data.map((d) => d.date ?? d.month).join(',')} />
    ),
  }
})

type MockResponse = { status?: number; body: string }
type Responses = Partial<Record<'summary' | 'daily' | 'monthly' | 'breakdown', MockResponse>>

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
  interview_capacity: { active: 3, limit: 10, org_limit: 4 },
}

// Backend はどの表も古い順で返し、画面が新しい順に並べ替える
const DAILY = {
  daily: [
    { date: '2026-11-28', total_cost_usd: 1.25, total_tokens: 1000, call_count: 11 },
    { date: '2026-11-29', total_cost_usd: 2.5, total_tokens: 2000, call_count: 22 },
  ],
  realtime_daily: [
    { date: '2026-11-20', total_cost_usd: 0.25, total_duration_seconds: 120, session_count: 1, user_count: 1, total_input_audio_tokens: 1, total_output_audio_tokens: 2, total_input_text_tokens: 3, total_output_text_tokens: 4 },
    { date: '2026-11-21', total_cost_usd: 0.5, total_duration_seconds: 300, session_count: 2, user_count: 1, total_input_audio_tokens: 1, total_output_audio_tokens: 2, total_input_text_tokens: 3, total_output_text_tokens: 4 },
  ],
}

const MONTHLY = {
  monthly: [
    { month: '2026-10', total_cost_usd: 12.5, total_tokens: 20000, call_count: 150 },
    { month: '2026-11', total_cost_usd: 30.1234, total_tokens: 50000, call_count: 400 },
  ],
}

const BREAKDOWN = {
  breakdown: [{ key: 'interview', total_cost_usd: 4.5, total_tokens: 9000, call_count: 90, avg_latency_ms: 812.6, cache_hit_count: 7 }],
}

const ok = (body: unknown): MockResponse => ({ body: JSON.stringify(body) })

const originalFetch = global.fetch

function mockFetch(responses: Responses = {}) {
  const pick = (key: keyof Responses, fallback: MockResponse) => responses[key] ?? fallback
  const fetchMock = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
    const url = String(input)
    let res: MockResponse
    // 子の AIBudgetSettings が読む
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
  const el = heading.closest('.MuiCard-root') as HTMLElement | null
  if (!el) throw new Error(`カードが見つからない: ${String(title)}`)
  return el
}

/** KPI のカードの値（ラベルのすぐ下の要素） */
function kpiValue(label: string): HTMLElement {
  const value = screen.getByText(label).nextElementSibling as HTMLElement | null
  if (!value) throw new Error(`KPI の値が見つからない: ${label}`)
  return value
}

/** 表の行（見出しの行を除く）ごとに、n 列目のセルの文字を取る */
function column(table: HTMLElement, n: number): (string | null)[] {
  return within(table)
    .getAllByRole('row')
    .slice(1)
    .map((r) => within(r).getAllByRole('cell')[n].textContent)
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

  it('4つの API を管理者のメールつきで呼び、各 KPI を表示する', async () => {
    const fetchMock = mockFetch()
    render(<PageContent />)

    expect(await screen.findByText('$61.5000')).toBeInTheDocument()
    expect(costCalls(fetchMock).sort()).toEqual([
      '/api/admin/costs',
      '/api/admin/costs/breakdown?by=feature&days=30',
      '/api/admin/costs/daily?days=30',
      '/api/admin/costs/monthly?months=12',
    ])
    for (const call of fetchMock.mock.calls.filter((c) => costCalls(fetchMock).includes(String(c[0])))) {
      expect(call[1]).toEqual({ headers: { 'X-Admin-Email': 'admin@example.com' } })
    }
    // 過去30日：1.25 + 2.5、コール数 11 + 22
    expect(kpiValue('過去30日合計コスト')).toHaveTextContent(/^\$3\.7500$/)
    expect(kpiValue('過去30日 APIコール数')).toHaveTextContent(/^33$/)
    expect(kpiValue('Realtime 今月コスト')).toHaveTextContent(/^\$3\.2500$/)
    expect(screen.getByText('active: 2')).toBeInTheDocument()
    expect(kpiValue('面接 同時数')).toHaveTextContent(/^3$/)
    expect(screen.getByText('上限: 10（学校ごと 4）')).toBeInTheDocument()
    // 観察モード（enforce: false）なら残りに印を付ける
    expect(kpiValue('企業 Search 今月')).toHaveTextContent(/^1,900 \/ 2,000$/)
    expect(screen.getByText('残 100 (observe)')).toBeInTheDocument()
  })

  it.each([
    [10, 'green', GREEN],
    [20, 'green', GREEN],
    [20.0001, 'yellow', YELLOW],
    [50, 'yellow', YELLOW],
    [50.0001, 'red', RED],
  ])('今月の合計が %p ドルなら、色は %s（20ドル以下は緑、50ドル以下は黄、それより上は赤）', async (cost, _name, color) => {
    mockFetch({ summary: ok({ ...SUMMARY, current_month_cost_usd: cost }) })
    render(<PageContent />)
    expect(await screen.findByText(`$${cost.toFixed(4)}`)).toHaveStyle({ color })
  })

  it.each([
    ['残り 200', 'green', GREEN, { remaining: 200, exceeded: false }],
    ['残り 199', 'yellow', YELLOW, { remaining: 199, exceeded: false }],
    ['上限超え', 'red', RED, { remaining: 0, exceeded: true }],
  ])('企業 Search が %s なら、件数の色は %s（残り 200 未満は黄、上限を超えたら赤）', async (_label, _name, color, state) => {
    mockFetch({ summary: ok({ ...SUMMARY, company_search: { ...SUMMARY.company_search, enforce: true, ...state } }) })
    render(<PageContent />)
    expect(await screen.findByText(`残 ${state.remaining}`)).toBeInTheDocument()
    expect(kpiValue('企業 Search 今月')).toHaveStyle({ color })
  })

  it('日次・月次・Realtime の表は新しい順に並べ、グラフには古い順のままそれぞれのデータを渡す', async () => {
    mockFetch()
    render(<PageContent />)
    await screen.findByText('$61.5000')

    const daily = card('日次コスト推移')
    expect(column(daily, 0)).toEqual(['2026-11-29', '2026-11-28'])
    expect(column(daily, 1)).toEqual(['$2.500000', '$1.250000'])
    expect(within(daily).getByTestId('cost-chart')).toHaveAttribute('data-labels', '2026-11-28,2026-11-29')

    const monthly = card('月次コスト推移（過去12ヶ月）')
    expect(column(monthly, 0)).toEqual(['2026-11', '2026-10'])
    expect(column(monthly, 1)).toEqual(['$30.1234', '$12.5000'])
    expect(within(monthly).getByTestId('cost-chart')).toHaveAttribute('data-labels', '2026-10,2026-11')

    const realtime = card(/Realtime 利用状況/)
    expect(realtime).toHaveTextContent('過去30日合計: $0.7500')
    expect(column(realtime, 0)).toEqual(['2026-11-21', '2026-11-20'])
    // 3列目の「時間 (分)」は、秒を分にして出す（300秒 → 5.0分、120秒 → 2.0分）
    expect(column(realtime, 2)).toEqual(['5.0', '2.0'])
    expect(within(realtime).getByTestId('cost-chart')).toHaveAttribute('data-labels', '2026-11-20,2026-11-21')

    const users = card('Realtime ユーザー別利用（過去30日）')
    expect(column(users, 0)).toEqual(['42'])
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
      summary: ok({ current_month_cost_usd: 0, model_breakdown: [] }),
      daily: ok({ daily: [], realtime_daily: [] }),
      monthly: ok({ monthly: [] }),
      breakdown: ok({ breakdown: [] }),
    })
    render(<PageContent />)
    // 今の画面は、読み込む前も同じ「データなし」を出す（既存の挙動）。それと取り違えないよう、
    // 読み込み中の印が出て、消えるまで待ってから確かめる
    expect(screen.getByRole('progressbar', { name: 'コストを読み込み中' })).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByRole('progressbar', { name: 'コストを読み込み中' })).not.toBeInTheDocument())

    // 日次：グラフと表の2つ、月次：グラフと表の2つ、Realtime：グラフと表の2つ（SOCAIAGENT-813）
    expect(within(card('日次コスト推移')).getAllByText('データなし')).toHaveLength(2)
    expect(within(card('月次コスト推移（過去12ヶ月）')).getAllByText('データなし')).toHaveLength(2)
    expect(within(card(/Realtime 利用状況/)).getAllByText('データなし')).toHaveLength(2)
    expect(within(card('AI利用量の内訳（過去30日）')).getByText('データなし')).toBeInTheDocument()
    expect(within(card('モデル別コスト内訳（過去30日）')).getByText('データなし')).toBeInTheDocument()
    expect(screen.queryByTestId('cost-chart')).not.toBeInTheDocument()
  })

  it('企業 Search の集計が無いときは、上限を既定の 2000 として、残りは「—」にする', async () => {
    mockFetch({ summary: ok({ current_month_cost_usd: 1, model_breakdown: [] }) })
    render(<PageContent />)
    expect(await screen.findByText('$1.0000')).toBeInTheDocument()
    expect(screen.getByText('残 —')).toBeInTheDocument()
    expect(kpiValue('企業 Search 今月')).toHaveTextContent(/^0 \/ 2,000$/)
  })

  it('どれかの API がエラーを返したら、その文言を出し、集計は更新しない（初期の $0.0000 のまま）。「閉じる」で消せる', async () => {
    mockFetch({ breakdown: { status: 500, body: JSON.stringify({ error: '内訳の集計に失敗しました' }) } })
    render(<PageContent />)

    expect(await screen.findByText('内訳の集計に失敗しました')).toBeInTheDocument()
    expect(kpiValue('今月の合計コスト')).toHaveTextContent(/^\$0\.0000$/)
    expect(screen.queryByText('$61.5000')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '閉じる' }))
    expect(screen.queryByText('内訳の集計に失敗しました')).not.toBeInTheDocument()
  })

  // FE のプロキシ（jsonFromProxyResult）を通ると、200 の空は {} に、JSON でない 400 以上は {error: 本文} に変わる。
  // ここで確かめるのは、プロキシを通さずに届いた直接の応答を、画面の側でも受け止められること
  it.each([
    ['空の応答（200）', { status: 200, body: '' }, 'サーバーから空の応答が返りました'],
    ['空白だけの応答（502）', { status: 502, body: '  ' }, 'コストの取得に失敗しました (502)'],
    ['JSON でない応答（500）', { status: 500, body: '<html>Internal Server Error</html>' }, 'コストの取得に失敗しました (500)'],
  ])('プロキシを通さない直接の応答が %s のときも、分かる文言で失敗を知らせる', async (_label, summary, message) => {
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

  it('保存されている利用者が管理者でなければ、トップ（/）へ移り、コストの API は呼ばない', async () => {
    mockStoredUser = { is_admin: false, email: 'student@example.com' }
    // jsdom はページの移動を実装しておらず、location.href に入れると「Not implemented: navigation」を出す。
    // window.location は差し替えられないため、この知らせで移ろうとしたことを確かめる
    const consoleError = jest.spyOn(console, 'error').mockImplementation(() => {})
    const initialUrl = window.location.href
    window.history.pushState({}, '', '/admin/costs')
    const fetchMock = mockFetch()
    render(<PageContent />)

    await waitFor(() =>
      expect(consoleError.mock.calls.some((args) => String(args[0]).includes('Not implemented: navigation'))).toBe(true),
    )
    expect(costCalls(fetchMock)).toEqual([])
    window.history.pushState({}, '', initialUrl)
  })
})

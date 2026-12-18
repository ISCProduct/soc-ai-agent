/**
 * @jest-environment jsdom
 */
import { act, render, screen, within } from '@testing-library/react'
import PageContent from '@/app/admin/costs/page-content'

// SOCAIAGENT-811: 読み込み中は「データなし」ではなく「読み込み中」を出す
// SOCAIAGENT-813: Realtime の表（日次・ユーザー別）も、0件なら「データなし」を出す

jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace: jest.fn() }),
}))

jest.mock('@/lib/admin/use-require-platform-admin', () => ({ useRequirePlatformAdmin: () => true }))
jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ is_admin: true, email: 'admin@example.com' }),
    // 子の AIBudgetSettings（AI 利用上限の設定）が使う
    getAdminFetchHeaders: () => ({}),
  },
}))
// グラフは本物の部品を同期で描く（0件のときの「データなし」は部品の中の分岐）。recharts は jsdom で描かないので印だけにする
jest.mock('next/dynamic', () => (loader: () => unknown) => {
  if (String(loader).includes('cost-bar-chart')) return require('@/app/admin/costs/cost-bar-chart').default
  throw new Error(`このテストで想定していない dynamic(): ${String(loader)}`)
})
jest.mock('recharts', () => ({
  ...jest.requireActual('recharts'),
  ResponsiveContainer: () => <div data-testid="cost-chart" />,
}))

const EMPTY: Record<string, unknown> = {
  '/api/admin/costs': { current_month_cost_usd: 0, model_breakdown: [], realtime: { current_month_cost_usd: 0, active_connections: 0, user_breakdown: [] } },
  daily: { daily: [], realtime_daily: [] },
  monthly: { monthly: [] },
  breakdown: { breakdown: [] },
}

const originalFetch = global.fetch
afterEach(() => {
  global.fetch = originalFetch
})

/** コストの API の応答を、release() を呼ぶまで返さない */
function mockFetch(bodies: Record<string, unknown>) {
  let release!: () => void
  const gate = new Promise<void>((r) => (release = r))
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
    const url = String(input)
    if (url.startsWith('/api/admin/ai-budgets')) return { ok: true, status: 200, text: async () => JSON.stringify({ settings: [], total: 0 }) }
    await gate
    const key = url === '/api/admin/costs' ? url : (url.match(/\/api\/admin\/costs\/(\w+)/)?.[1] ?? url)
    return { ok: true, status: 200, text: async () => JSON.stringify(bodies[key] ?? {}) }
  }) as unknown as typeof fetch
  return () => act(async () => release())
}

function card(title: string | RegExp): HTMLElement {
  return screen.getByText(title).closest('.MuiCard-root') as HTMLElement
}

const CARDS: [string | RegExp, number][] = [
  // [見出し, 0件のときの空の表示の数（グラフ・表）]
  ['日次コスト推移', 2],
  ['月次コスト推移（過去12ヶ月）', 2],
  [/Realtime 利用状況/, 2],
  ['Realtime ユーザー別利用（過去30日）', 1],
  ['AI利用量の内訳（過去30日）', 1],
  ['モデル別コスト内訳（過去30日）', 1],
]

describe('API コストモニタリングの画面の空の表示', () => {
  it('読み込み中は、どの欄にも「データなし」を出さず「読み込み中」を出す', async () => {
    const release = mockFetch(EMPTY)
    render(<PageContent />)
    for (const [title, n] of CARDS) {
      expect({ title: String(title), loading: within(card(title)).getAllByText('読み込み中').length }).toEqual({ title: String(title), loading: n })
      expect(within(card(title)).queryByText('データなし')).toBeNull()
    }
    await release()
  })

  it('読み込み終わって0件なら、Realtime の表も含め、どの欄にも「データなし」を出す', async () => {
    const release = mockFetch(EMPTY)
    render(<PageContent />)
    await release()
    for (const [title, n] of CARDS) {
      expect({ title: String(title), empty: within(card(title)).getAllByText('データなし').length }).toEqual({ title: String(title), empty: n })
      expect(within(card(title)).queryByText('読み込み中')).toBeNull()
    }
    expect(screen.queryByTestId('cost-chart')).toBeNull()
  })

  it('データがあれば、Realtime の表に空の行を出さない', async () => {
    const release = mockFetch({
      ...EMPTY,
      '/api/admin/costs': {
        current_month_cost_usd: 1,
        model_breakdown: [],
        realtime: {
          current_month_cost_usd: 1,
          active_connections: 0,
          user_breakdown: [{ user_id: 42, total_cost_usd: 1, total_duration_seconds: 60, session_count: 1, total_input_audio_tokens: 0, total_output_audio_tokens: 0, total_input_text_tokens: 0, total_output_text_tokens: 0 }],
        },
      },
      daily: {
        daily: [],
        realtime_daily: [{ date: '2026-11-29', total_cost_usd: 1, total_duration_seconds: 60, session_count: 1, user_count: 1, total_input_audio_tokens: 0, total_output_audio_tokens: 0, total_input_text_tokens: 0, total_output_text_tokens: 0 }],
      },
    })
    render(<PageContent />)
    await release()
    const realtime = card(/Realtime 利用状況/)
    expect(within(realtime).getByText('2026-11-29')).toBeInTheDocument()
    expect(within(realtime).queryByText('データなし')).toBeNull()
    const users = card('Realtime ユーザー別利用（過去30日）')
    expect(within(users).getByText('42')).toBeInTheDocument()
    expect(within(users).queryByText('データなし')).toBeNull()
  })
})

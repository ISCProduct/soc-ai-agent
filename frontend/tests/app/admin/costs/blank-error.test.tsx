/**
 * @jest-environment jsdom
 */
import { render, screen } from '@testing-library/react'
import PageContent from '@/app/admin/costs/page-content'

// SOCAIAGENT-812: エラーの文言が空白だけでも、文字の無いエラーの帯にしない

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
jest.mock('next/dynamic', () => () => function ChartStub() {
  return null
})

const originalFetch = global.fetch
afterEach(() => {
  global.fetch = originalFetch
})

function mockFetch(summary: { status: number; body: string }) {
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
    const url = String(input)
    const res = url === '/api/admin/costs'
      ? summary
      : url.startsWith('/api/admin/ai-budgets')
        ? { status: 200, body: JSON.stringify({ settings: [], total: 0 }) }
        : { status: 200, body: '{}' }
    return { ok: res.status < 400, status: res.status, text: async () => res.body }
  }) as unknown as typeof fetch
}

describe('API コストモニタリングの画面のエラーの文言', () => {
  it('エラーの文言が空白だけなら、決まった文言を出す', async () => {
    mockFetch({ status: 502, body: JSON.stringify({ error: '   ' }) })
    render(<PageContent />)
    expect(await screen.findByText('コストの取得に失敗しました')).toBeInTheDocument()
  })

  it('エラーの文言の前後の空白は落として出す', async () => {
    mockFetch({ status: 500, body: JSON.stringify({ error: '  集計に失敗しました \n' }) })
    render(<PageContent />)
    expect(await screen.findByText('集計に失敗しました')).toBeInTheDocument()
  })
})

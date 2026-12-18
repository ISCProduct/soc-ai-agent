/**
 * @jest-environment jsdom
 */
// SOCAIAGENT-736: CSV 出力が失敗したとき、エラー応答を user_scores.csv として保存させず画面に出す
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import PageContent from '@/app/admin/dashboard/page-content'

jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace: jest.fn() }),
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
  },
}))
jest.mock('@/lib/entitlements', () => ({
  ...jest.requireActual('@/lib/entitlements'),
  fetchEntitlements: async () => ({ plan: 'pro', features: { export: true } }),
}))
// 独自に fetch する部品は本テストの対象外
jest.mock('@/components/admin/SchoolFilterSelect', () => ({ SchoolFilterSelect: () => null }))
jest.mock('@/components/admin/ConversionFunnelCard', () => ({ ConversionFunnelCard: () => null }))

const originalFetch = global.fetch

// jsdom には Response が無いため、画面が使うメンバーだけを持つ応答を返す
function mockExport(status: number) {
  global.fetch = jest.fn().mockImplementation((input: RequestInfo | URL) => {
    if (String(input).startsWith('/api/admin/dashboard/export')) {
      return Promise.resolve({ ok: status < 400, status, blob: async () => new Blob(['ユーザーID\n']) })
    }
    return Promise.resolve({ ok: true, status: 200, json: async () => ({ users: [], total: 0 }) })
  })
}

describe('管理ダッシュボード CSV エクスポート', () => {
  const createObjectURL = jest.fn(() => 'blob:mock')
  let click: jest.SpyInstance

  beforeEach(() => {
    URL.createObjectURL = createObjectURL
    URL.revokeObjectURL = jest.fn()
    click = jest.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
  })
  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
    createObjectURL.mockClear()
  })

  async function clickExport() {
    render(<PageContent />)
    const button = await screen.findByRole('button', { name: /CSV エクスポート/ })
    await waitFor(() => expect(button).not.toBeDisabled())
    fireEvent.click(button)
  }

  it.each([
    [413, '出力対象が多すぎます。学校で絞り込んで出力してください。'],
    [500, 'CSV の出力に失敗しました。しばらくしてから再試行してください。'],
  ])('%i のときはダウンロードせずエラーを表示する', async (status, message) => {
    mockExport(status)
    await clickExport()

    expect(await screen.findByText(message)).toBeInTheDocument()
    expect(createObjectURL).not.toHaveBeenCalled()
    expect(click).not.toHaveBeenCalled()
  })

  it('成功時は CSV をダウンロードする', async () => {
    mockExport(200)
    await clickExport()

    await waitFor(() => expect(click).toHaveBeenCalledTimes(1))
    expect(createObjectURL).toHaveBeenCalledTimes(1)
  })
})

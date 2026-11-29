/**
 * @jest-environment jsdom
 */
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/applications/page-content'

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
    getAdminFetchHeaders: () => ({}),
  },
}))

// 学校絞り込みUIは担当校なしで固定し、初回ロードを即解決させる
jest.mock('@/lib/admin/school-access', () => ({
  getAdminSchoolAccess: async () => ({ restricted: false, schools: [] }),
}))

const TOTAL = 51
const originalFetch = global.fetch

/** offset から1ページ分（最大50件）の合成データを返す一覧 API のモック */
function mockPagedList() {
  const fetchMock = jest.fn().mockImplementation((input: RequestInfo | URL) => {
    const url = new URL(String(input), 'http://localhost')
    const offset = Number(url.searchParams.get('offset') ?? 0)
    const limit = Number(url.searchParams.get('limit') ?? 50)
    const applications = Array.from({ length: Math.max(0, Math.min(limit, TOTAL - offset)) }, (_, i) => ({
      id: offset + i + 1,
      user_id: 100 + offset + i,
      company_id: 1,
      company_name: `テスト企業${offset + i + 1}`,
      status: 'applied',
      notes: '',
    }))
    return Promise.resolve({ ok: true, status: 200, json: async () => ({ applications, total: TOTAL }) })
  })
  global.fetch = fetchMock
  return fetchMock
}

const listCalls = (fetchMock: jest.Mock) =>
  fetchMock.mock.calls
    .map(([input]) => new URL(String(input), 'http://localhost'))
    .filter((u) => u.pathname === '/api/admin/applications')

describe('管理画面の応募一覧 ページ送り (SOCAIAGENT-739)', () => {
  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  it('51件目は次のページで offset=50 を送って取得できる', async () => {
    const fetchMock = mockPagedList()
    render(<PageContent />)

    expect(await screen.findByText('テスト企業1')).toBeInTheDocument()
    expect(screen.queryByText('テスト企業51')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '次のページ' }))

    expect(await screen.findByText('テスト企業51')).toBeInTheDocument()
    const last = listCalls(fetchMock).at(-1)
    expect(last?.searchParams.get('offset')).toBe('50')
    expect(last?.searchParams.get('limit')).toBe('50')
  })

  it('絞り込みを変えると offset を付けずに1ページ目から取り直す', async () => {
    const fetchMock = mockPagedList()
    render(<PageContent />)

    await screen.findByText('テスト企業1')
    fireEvent.click(screen.getByRole('button', { name: '次のページ' }))
    await screen.findByText('テスト企業51')

    fireEvent.mouseDown(screen.getByRole('combobox', { name: 'ステータス' }))
    fireEvent.click(within(screen.getByRole('listbox')).getByRole('option', { name: '書類選考中' }))

    await waitFor(() => {
      const last = listCalls(fetchMock).at(-1)
      expect(last?.searchParams.get('status')).toBe('document_screening')
      expect(last?.searchParams.has('offset')).toBe(false)
    })
    expect(await screen.findByText('テスト企業1')).toBeInTheDocument()
  })
})

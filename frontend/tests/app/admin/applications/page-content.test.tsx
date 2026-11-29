/**
 * @jest-environment jsdom
 */
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/applications/page-content'
import { STATUS_LABELS, adminNextStatuses } from '@/lib/application-status'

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

/**
 * 応募51件（すべて applied）を持つ一覧 API のモック。status で絞り込み、offset から1ページ分（最大50件）を返す。
 * PATCH でステータスを書き替えると以降の一覧に反映される。
 */
function mockPagedList() {
  const store = Array.from({ length: TOTAL }, (_, i) => ({
    id: i + 1,
    user_id: 100 + i,
    company_id: 1,
    company_name: `テスト企業${i + 1}`,
    status: 'applied',
    notes: '',
  }))
  const fetchMock = jest.fn().mockImplementation((input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://localhost')
    if ((init?.method || 'GET').toUpperCase() === 'PATCH') {
      const id = Number(url.pathname.split('/').at(-2))
      const target = store.find((a) => a.id === id)
      if (target) target.status = JSON.parse(String(init?.body)).status
      return Promise.resolve({ ok: true, status: 200, json: async () => target })
    }
    const status = url.searchParams.get('status')
    const offset = Number(url.searchParams.get('offset') ?? 0)
    const limit = Number(url.searchParams.get('limit') ?? 50)
    const matched = store.filter((a) => !status || a.status === status)
    const applications = matched.slice(offset, offset + limit).map((a) => ({ ...a }))
    return Promise.resolve({ ok: true, status: 200, json: async () => ({ applications, total: matched.length }) })
  })
  global.fetch = fetchMock
  return fetchMock
}

/** 一覧上部のステータス絞り込みを切り替える */
function selectStatusFilter(label: string) {
  fireEvent.mouseDown(screen.getByRole('combobox', { name: 'ステータス' }))
  fireEvent.click(within(screen.getByRole('listbox')).getByRole('option', { name: label }))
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

    selectStatusFilter('書類選考中')

    await waitFor(() => {
      const last = listCalls(fetchMock).at(-1)
      expect(last?.searchParams.get('status')).toBe('document_screening')
      expect(last?.searchParams.has('offset')).toBe(false)
    })
    expect(await screen.findByText('この条件に当てはまる応募はありません')).toBeInTheDocument()
  })

  it('絞り込み中に最終ページの唯一の行を別ステータスへ更新すると、有効な最終ページへ戻って行が表示される', async () => {
    mockPagedList()
    render(<PageContent />)

    await screen.findByText('テスト企業1')
    selectStatusFilter(STATUS_LABELS.applied)
    await screen.findByText('テスト企業1')
    fireEvent.click(screen.getByRole('button', { name: '次のページ' }))

    const row = (await screen.findByText('テスト企業51')).closest('tr') as HTMLElement
    fireEvent.mouseDown(within(row).getByRole('combobox'))
    fireEvent.click(within(screen.getByRole('listbox')).getByRole('option', { name: STATUS_LABELS[adminNextStatuses('applied')[0]] }))
    fireEvent.click(within(row).getByRole('button', { name: '更新' }))

    // 総件数が50件に減っても空のページに取り残されず、1ページ目の行が見える
    expect(await screen.findByText('テスト企業1')).toBeInTheDocument()
    expect(screen.queryByText('テスト企業51')).not.toBeInTheDocument()
  })
})

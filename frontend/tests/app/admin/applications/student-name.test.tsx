/**
 * @jest-environment jsdom
 */
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import PageContent from '@/app/admin/applications/page-content'

jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace: jest.fn() }),
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
    getAdminFetchHeaders: () => ({}),
  },
}))

jest.mock('@/lib/admin/school-access', () => ({
  getAdminSchoolAccess: async () => ({ restricted: false, schools: [] }),
}))

const originalFetch = global.fetch

function mockList(rows: Array<Record<string, unknown>>) {
  const fetchMock = jest.fn().mockResolvedValue({
    ok: true,
    status: 200,
    json: async () => ({ applications: rows, total: rows.length }),
  })
  global.fetch = fetchMock
  return fetchMock
}

const listUrls = (fetchMock: jest.Mock) =>
  fetchMock.mock.calls
    .map(([input]) => new URL(String(input), 'http://localhost'))
    .filter((u) => u.pathname === '/api/admin/applications')

describe('管理画面の応募一覧 氏名表示と氏名検索 (SOCAIAGENT-1014)', () => {
  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  it('学生は数値の user_id ではなく氏名で表示する', async () => {
    mockList([
      { id: 11, user_id: 4321, company_id: 1, company_name: 'テスト企業', user_name: 'テスト太郎', user_email: 'taro@example.test', status: 'applied', notes: '' },
    ])
    render(<PageContent />)

    expect(await screen.findByText('テスト太郎')).toBeInTheDocument()
    expect(screen.getByText('taro@example.test')).toBeInTheDocument()
    expect(screen.queryByText('4321')).not.toBeInTheDocument()
    expect(screen.getByRole('columnheader', { name: '学生' })).toBeInTheDocument()
    expect(screen.queryByRole('columnheader', { name: 'ID' })).not.toBeInTheDocument()
  })

  it('氏名が空の行は、数値IDではなく未登録の旨を表示する', async () => {
    mockList([{ id: 12, user_id: 777, company_id: 1, company_name: 'テスト企業', user_name: '', status: 'applied', notes: '' }])
    render(<PageContent />)

    expect(await screen.findByText('氏名未登録')).toBeInTheDocument()
    expect(screen.queryByText('777')).not.toBeInTheDocument()
  })

  it('氏名を入力すると、前後の空白を除いた q で取り直し、検索語を空に戻すと q を外す', async () => {
    const fetchMock = mockList([
      { id: 11, user_id: 1, company_id: 1, company_name: 'テスト企業', user_name: 'テスト太郎', status: 'applied', notes: '' },
    ])
    render(<PageContent />)
    await screen.findByText('テスト太郎')
    expect(listUrls(fetchMock).at(-1)?.searchParams.has('q')).toBe(false)

    const box = screen.getByRole('searchbox', { name: '学生の氏名で検索' })
    fireEvent.change(box, { target: { value: ' テスト ' } })

    await waitFor(() => expect(listUrls(fetchMock).at(-1)?.searchParams.get('q')).toBe('テスト'))
    expect(listUrls(fetchMock).at(-1)?.searchParams.has('offset')).toBe(false)

    fireEvent.change(box, { target: { value: '' } })
    await waitFor(() => expect(listUrls(fetchMock).at(-1)?.searchParams.has('q')).toBe(false))
  })

  it('検索で0件のときは、検索語が原因だと分かる案内を出す', async () => {
    mockList([])
    render(<PageContent />)
    await screen.findByText('まだ応募はありません')

    fireEvent.change(screen.getByRole('searchbox', { name: '学生の氏名で検索' }), { target: { value: 'テスト' } })

    expect(await screen.findByText('この条件に当てはまる応募はありません')).toBeInTheDocument()
  })
})

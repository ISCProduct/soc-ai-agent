/**
 * @jest-environment jsdom
 */
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import PageContent from '@/app/admin/interviews/page-content'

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

function mockList(sessions: Array<Record<string, unknown>>) {
  const fetchMock = jest.fn().mockResolvedValue({
    ok: true,
    status: 200,
    json: async () => ({ sessions, total: sessions.length }),
  })
  global.fetch = fetchMock
  return fetchMock
}

const listUrls = (fetchMock: jest.Mock) =>
  fetchMock.mock.calls
    .map(([input]) => new URL(String(input), 'http://localhost'))
    .filter((u) => u.pathname === '/api/admin/interviews')

describe('管理画面の面接一覧 氏名表示と氏名検索 (SOCAIAGENT-1014)', () => {
  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  it('学生を氏名で表示し、内部向けの列（ID・ユーザーID・作成日時）を出さない', async () => {
    mockList([
      { id: 31, user_id: 4321, student_name: 'テスト太郎', status: 'finished', started_at: '2026-12-01T09:00:00Z', created_at: '2026-12-01T08:00:00Z' },
    ])
    render(<PageContent />)

    expect(await screen.findByText('テスト太郎')).toBeInTheDocument()
    expect(screen.queryByText('4321')).not.toBeInTheDocument()
    const headers = screen.getAllByRole('columnheader').map((h) => h.textContent)
    expect(headers).toEqual(['学生', '志望企業', 'ポジション', 'ステータス', '開始日時', '操作'])
  })

  it('氏名が空の行は、数値IDではなく未登録の旨を表示する', async () => {
    mockList([{ id: 32, user_id: 777, student_name: '', status: 'created', created_at: '2026-12-01T08:00:00Z' }])
    render(<PageContent />)

    expect(await screen.findByText('氏名未登録')).toBeInTheDocument()
    expect(screen.queryByText('777')).not.toBeInTheDocument()
  })

  it('氏名を入力すると、前後の空白を除いた q とページ先頭で取り直す', async () => {
    const fetchMock = mockList([
      { id: 31, user_id: 1, student_name: 'テスト太郎', status: 'finished', created_at: '2026-12-01T08:00:00Z' },
    ])
    render(<PageContent />)
    await screen.findByText('テスト太郎')
    expect(listUrls(fetchMock).at(-1)?.searchParams.has('q')).toBe(false)

    fireEvent.change(screen.getByRole('searchbox', { name: '学生の氏名で検索' }), { target: { value: ' テスト ' } })

    await waitFor(() => expect(listUrls(fetchMock).at(-1)?.searchParams.get('q')).toBe('テスト'))
    expect(listUrls(fetchMock).at(-1)?.searchParams.get('page')).toBe('1')
  })

  it('検索で0件のときは、検索語が原因だと分かる案内を出す', async () => {
    mockList([])
    render(<PageContent />)
    await screen.findByText('まだ面接セッションはありません')

    fireEvent.change(screen.getByRole('searchbox', { name: '学生の氏名で検索' }), { target: { value: 'テスト' } })

    expect(await screen.findByText('この条件に当てはまる面接セッションはありません')).toBeInTheDocument()
  })
})

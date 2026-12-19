/**
 * @jest-environment jsdom
 */
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import PageContent from '@/app/admin/student-insights/page-content'

jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace: jest.fn() }),
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'teacher@example.com', is_admin: true }),
    getAdminFetchHeaders: () => ({}),
  },
}))

const STUDENT = {
  user_id: 3,
  name: '生徒A',
  email: 'a@example.com',
  type_label: '安定志向',
  top_categories: [],
  suited_industries: [],
  low_match_applications: [{ company_name: 'X社', match_score: 20, status: 'applied' }],
  resume_status: { needs_attention: true, has_document: false, reason: '未提出' },
  data_available: true,
}

const originalFetch = global.fetch
const schoolAccess = {
  ok: true,
  status: 200,
  text: async () => JSON.stringify({ restricted: false, schools: [] }),
}

afterEach(() => {
  global.fetch = originalFetch
})

test('片方の案内を送っても、もう片方の案内は送信できる', async () => {
  const posts: string[] = []
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (url === '/api/admin/me/school-access') {
      return schoolAccess
    }
    if (url.includes('/guidances')) {
      posts.push(JSON.parse(String(init?.body)).kind)
      return { ok: true, status: 201, json: async () => ({}), text: async () => '{}' }
    }
    return { ok: true, status: 200, text: async () => JSON.stringify({ students: [STUDENT], total: 1 }) }
  })

  render(<PageContent />)
  fireEvent.click(await screen.findByRole('button', { name: '応募先の見直しを案内する' }))

  await waitFor(() => expect(screen.getByRole('button', { name: '送信済（学生のホームに表示中）' })).toBeDisabled())
  const resumeButton = screen.getByRole('button', { name: '履歴書の見直しを案内する' })
  expect(resumeButton).toBeEnabled()

  fireEvent.click(resumeButton)
  await waitFor(() => expect(screen.getAllByRole('button', { name: '送信済（学生のホームに表示中）' })).toHaveLength(2))
  expect(posts).toEqual(['low_match', 'resume'])
})

test.each([
  [{ message: '指定された学校のデータは閲覧できません' }, '指定された学校のデータは閲覧できません'],
  [{ error: 'Forbidden' }, '生徒の傾向分析を閲覧する権限がありません。担当の管理者に確認してください。'],
])('傾向分析APIの403を表示し、該当生徒なしの案内は出さない (%j)', async (body, message) => {
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
    if (String(input) === '/api/admin/me/school-access') {
      return schoolAccess
    }
    return { ok: false, status: 403, text: async () => JSON.stringify(body) }
  })

  render(<PageContent />)
  expect(await screen.findByText(message)).toBeInTheDocument()
  expect(screen.queryByText('担当の生徒がまだいません')).not.toBeInTheDocument()
})

test('担当校がない職員には担当校の設定が必要なことを伝える', async () => {
  global.fetch = jest.fn().mockResolvedValue({
    ok: true,
    status: 200,
    text: async () => JSON.stringify({ restricted: true, schools: null }),
  })

  render(<PageContent />)

  expect(await screen.findByText(/担当校が設定されていません/)).toBeInTheDocument()
  expect(global.fetch).toHaveBeenCalledTimes(1)
  expect(screen.queryByText('生徒の一覧を読み込み中')).not.toBeInTheDocument()
})

test('学校アクセスの取得に失敗したら、理由を表示して傾向分析APIの呼び出しを止める', async () => {
  global.fetch = jest.fn().mockResolvedValue({
    ok: false,
    status: 403,
    text: async () => JSON.stringify({ error: 'Forbidden' }),
  })

  render(<PageContent />)
  expect(await screen.findByText(/学校アクセス情報を確認する権限がありません/)).toBeInTheDocument()
  const urls = jest.mocked(global.fetch).mock.calls.map(([url]) => String(url))
  expect(urls).toEqual(['/api/admin/me/school-access'])
  expect(screen.queryByText('生徒の一覧を読み込み中')).not.toBeInTheDocument()
  expect(screen.queryByText('担当の生徒がまだいません')).not.toBeInTheDocument()
})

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

const student = (id: number, extra: Record<string, unknown> = {}) => ({
  user_id: id,
  name: `生徒${id}`,
  email: `s${id}@example.com`,
  type_label: '安定志向',
  top_categories: [],
  suited_industries: [],
  low_match_applications: [],
  resume_status: { needs_attention: false, has_document: true },
  data_available: true,
  ...extra,
})

const originalFetch = global.fetch
const FILTERED_TOTAL = 3
const OVERALL_TOTAL = 40
let requested: URL[]

beforeEach(() => {
  requested = []
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
    const url = String(input)
    if (url === '/api/admin/me/school-access') {
      return { ok: true, status: 200, text: async () => JSON.stringify({ restricted: false, schools: [] }) }
    }
    const u = new URL(url, 'http://localhost')
    requested.push(u)
    const filtered = ['low_match_only', 'resume_needs_attention_only', 'inactive_days', 'q'].some((k) => u.searchParams.has(k))
    const body = filtered
      ? { students: [student(1), student(2, { data_available: false, type_label: '分析データ不足' })], total: FILTERED_TOTAL }
      : { students: [student(1)], total: OVERALL_TOTAL }
    return { ok: true, status: 200, text: async () => JSON.stringify(body) }
  })
})

afterEach(() => {
  global.fetch = originalFetch
  window.history.replaceState({}, '', '/')
})

test('教員入口のリンクで絞り込み済みで開くと、適用中の条件と絞り込み後/全体の件数が見える', async () => {
  window.history.replaceState({}, '', '/admin/student-insights?low_match_only=true&inactive_days=14')
  render(<PageContent />)

  const status = await screen.findByTestId('student-filter-indicator')
  await waitFor(() => expect(status).toHaveTextContent(`該当 ${FILTERED_TOTAL}人 / 全体 ${OVERALL_TOTAL}人`))
  expect(status).toHaveTextContent('絞り込み中')
  expect(status).toHaveTextContent('マッチ度')
  expect(status).toHaveTextContent('活動がない')
  expect(status).not.toHaveTextContent('履歴書要対応')
})

test('「全体に戻す」で全条件とURLパラメータが外れ、1ページ目の全体一覧になる', async () => {
  window.history.replaceState({}, '', '/admin/student-insights?low_match_only=true&resume_needs_attention_only=true&inactive_days=14&school_id=7')
  render(<PageContent />)

  fireEvent.click(await screen.findByRole('button', { name: '全体に戻す' }))

  await waitFor(() => expect(screen.queryByRole('button', { name: '全体に戻す' })).not.toBeInTheDocument())
  const params = new URLSearchParams(window.location.search)
  expect(params.has('low_match_only')).toBe(false)
  expect(params.has('resume_needs_attention_only')).toBe(false)
  expect(params.has('inactive_days')).toBe(false)
  // 担当校の指定は絞り込みではないので残す
  expect(params.get('school_id')).toBe('7')
  const last = requested[requested.length - 1]
  expect(last.searchParams.get('offset')).toBe('0')
  expect(last.searchParams.has('low_match_only')).toBe(false)
})

test('絞り込みなしでは「全体に戻す」も絞り込み中の表示も出ない', async () => {
  render(<PageContent />)
  await screen.findByText('生徒1')
  expect(screen.queryByRole('button', { name: '全体に戻す' })).not.toBeInTheDocument()
  expect(screen.queryByTestId('student-filter-indicator')).not.toBeInTheDocument()
})

test('分析データ不足の生徒を「支援不要」「未活動」と断定せず、判断できない旨を添える', async () => {
  window.history.replaceState({}, '', '/admin/student-insights?low_match_only=true')
  render(<PageContent />)

  const status = await screen.findByTestId('student-filter-indicator')
  expect(status).toHaveTextContent('分析データが不足している生徒')
  expect(document.body).not.toHaveTextContent('支援不要')
  expect(document.body).not.toHaveTextContent('未活動')
})

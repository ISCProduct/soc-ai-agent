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
const FILTERED_TOTAL = 30 // 1ページ25件なので2ページ目がある
const OVERALL_TOTAL = 40
let requested: URL[]
const lastList = () => requested.filter((u) => u.searchParams.get('limit') !== '1').at(-1)!
let restrictedSchool = false
let failFiltered = false
let filteredHasNoData = true

beforeEach(() => {
  requested = []
  restrictedSchool = false
  failFiltered = false
  filteredHasNoData = true
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
    const url = String(input)
    if (url === '/api/admin/me/school-access') {
      return { ok: true, status: 200, text: async () => JSON.stringify(restrictedSchool ? { restricted: true, schools: [{ id: 7, organization_id: 1, name: 'A校', status: 'active' }] } : { restricted: false, schools: [] }) }
    }
    const u = new URL(url, 'http://localhost')
    requested.push(u)
    const filtered = ['low_match_only', 'resume_needs_attention_only', 'inactive_days', 'q'].some((k) => u.searchParams.has(k))
    if (filtered && failFiltered) return { ok: false, status: 500, text: async () => '{}' }
    const body = filtered
      ? { students: [student(1), ...(filteredHasNoData ? [student(2, { data_available: false, type_label: '分析データ不足' })] : [])], total: FILTERED_TOTAL }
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

test('「全体に戻す」で全条件とURLパラメータが外れ、2ページ目からでも1ページ目の全体一覧になり、担当校は残る', async () => {
  restrictedSchool = true
  window.history.replaceState({}, '', '/admin/student-insights?low_match_only=true&resume_needs_attention_only=true&inactive_days=14')
  render(<PageContent />)

  await screen.findByText('生徒1')
  await waitFor(() => expect(screen.getByRole('button', { name: /next page|次のページ/i })).toBeEnabled())
  fireEvent.click(screen.getByRole('button', { name: /next page|次のページ/i }))
  await waitFor(() => expect(lastList().searchParams.get('offset')).toBe('25'))

  fireEvent.click(screen.getByRole('button', { name: '全体に戻す' }))

  await waitFor(() => expect(screen.queryByRole('button', { name: '全体に戻す' })).not.toBeInTheDocument())
  const params = new URLSearchParams(window.location.search)
  expect(params.has('low_match_only')).toBe(false)
  expect(params.has('resume_needs_attention_only')).toBe(false)
  expect(params.has('inactive_days')).toBe(false)
  const last = lastList()
  expect(last.searchParams.get('offset')).toBe('0')
  expect(last.searchParams.has('low_match_only')).toBe(false)
  // 担当校の指定は絞り込みではないので、戻した後も全リクエストで維持される
  expect(last.searchParams.get('school_id')).toBe('7')
})

test('全体件数の取得は担当校を維持し、絞り込み条件を含まない', async () => {
  restrictedSchool = true
  window.history.replaceState({}, '', '/admin/student-insights?low_match_only=true')
  render(<PageContent />)
  const status = await screen.findByTestId('student-filter-indicator')
  await waitFor(() => expect(status).toHaveTextContent(`全体 ${OVERALL_TOTAL}人`))
  const baseline = requested.find((u) => u.searchParams.get('limit') === '1')!
  expect(baseline.searchParams.get('school_id')).toBe('7')
  expect(baseline.searchParams.has('low_match_only')).toBe(false)
  expect(baseline.searchParams.has('q')).toBe(false)
})

test('検索語だけで絞り込んだときも「全体に戻す」で検索語が消え全体一覧に戻る', async () => {
  render(<PageContent />)
  await screen.findByText('生徒1')
  fireEvent.change(screen.getByPlaceholderText('氏名・メール・学校名で検索'), { target: { value: '山田' } })
  const status = await screen.findByTestId('student-filter-indicator')
  expect(status).toHaveTextContent('検索: 山田')
  fireEvent.click(screen.getByRole('button', { name: '全体に戻す' }))
  await waitFor(() => expect(screen.queryByTestId('student-filter-indicator')).not.toBeInTheDocument())
  expect(screen.getByPlaceholderText('氏名・メール・学校名で検索')).toHaveValue('')
})

test('絞り込みなしでは「全体に戻す」も絞り込み中の表示も出ない', async () => {
  render(<PageContent />)
  await screen.findByText('生徒1')
  expect(screen.queryByRole('button', { name: '全体に戻す' })).not.toBeInTheDocument()
  expect(screen.queryByTestId('student-filter-indicator')).not.toBeInTheDocument()
})

test('一覧の取得に失敗したときは「該当 0人」と出さず、条件だけを示す', async () => {
  failFiltered = true
  window.history.replaceState({}, '', '/admin/student-insights?low_match_only=true')
  render(<PageContent />)
  const status = await screen.findByTestId('student-filter-indicator')
  await waitFor(() => expect(screen.getByText('傾向分析データの取得に失敗しました')).toBeInTheDocument())
  expect(status).toHaveTextContent('絞り込み中')
  expect(status).not.toHaveTextContent('該当')
})

test('分析データ不足の生徒が一覧にいるときだけ、断定せず判断できない旨を添える', async () => {
  window.history.replaceState({}, '', '/admin/student-insights?low_match_only=true')
  render(<PageContent />)

  const status = await screen.findByTestId('student-filter-indicator')
  await screen.findByText('生徒2')
  expect(screen.getByText('分析データ不足')).toBeInTheDocument()
  expect(status).toHaveTextContent('判断できません')
  expect(document.body).not.toHaveTextContent('支援不要')
  expect(document.body).not.toHaveTextContent('未活動')
  expect(document.body).not.toHaveTextContent('出ないことがあります')
})

test('分析データ不足の生徒がいない絞り込みでは、データ不足の注記を出さない', async () => {
  filteredHasNoData = false
  window.history.replaceState({}, '', '/admin/student-insights?low_match_only=true')
  render(<PageContent />)
  const status = await screen.findByTestId('student-filter-indicator')
  await waitFor(() => expect(status).toHaveTextContent('該当'))
  expect(status).not.toHaveTextContent('判断できません')
})

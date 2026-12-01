/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen } from '@testing-library/react'
import { JobHuntingStatusSummary } from '@/components/admin/JobHuntingStatusSummary'

// SOCAIAGENT-679: 教員の入口の先頭に出す就活状況。

const access = { restricted: true, schools: [{ id: 3, name: '合成学校' }] as { id: number; name: string }[] }

jest.mock('@/lib/auth', () => ({
  authService: { getAdminFetchHeaders: () => ({ 'X-Admin-Email': 't@example.com' }) },
}))
jest.mock('@/lib/admin/school-access', () => ({
  getAdminSchoolAccess: async () => access,
}))

const stage = (s: string, reached: number) => ({
  stage: s, reached, rate_of_students: 0, continued_from_previous: 0, continuation_rate: 0,
})

function mockFetch(responses: { status: number; body: unknown }[]) {
  const fn = jest.fn()
  for (const r of responses) fn.mockResolvedValueOnce({ ok: r.status < 400, status: r.status, json: async () => r.body })
  global.fetch = fn as unknown as typeof fetch
  return fn
}

const FUNNEL = { funnel: { students: 12, stages: [stage('diagnosis', 9), stage('applied', 5), stage('offered', 2)] } }

afterEach(() => {
  access.restricted = true
  access.schools = [{ id: 3, name: '合成学校' }]
})

test('担当校の学生数・応募・内定を人数で出す', async () => {
  const fetchMock = mockFetch([{ status: 200, body: FUNNEL }])
  render(<JobHuntingStatusSummary />)

  expect(await screen.findByText('12人')).toBeInTheDocument()
  expect(screen.getByText('応募した学生').nextSibling).toHaveTextContent('5人')
  expect(screen.getByText('内定がある学生').nextSibling).toHaveTextContent('2人')
  expect(String(fetchMock.mock.calls[0][0])).toContain('school_id=3')
  expect(screen.getByRole('link', { name: 'ダッシュボードで詳しく見る' })).toHaveAttribute('href', '/admin/dashboard')
})

test('学生が0人なら空の案内を出す', async () => {
  mockFetch([{ status: 200, body: { funnel: { students: 0, stages: [] } } }])
  render(<JobHuntingStatusSummary />)
  expect(await screen.findByText(/担当の学生がまだいません/)).toBeInTheDocument()
})

test('担当校が無い教員は取得せずに空の案内を出す', async () => {
  access.schools = []
  const fetchMock = mockFetch([])
  render(<JobHuntingStatusSummary />)
  expect(await screen.findByText(/担当の学生がまだいません/)).toBeInTheDocument()
  expect(fetchMock).not.toHaveBeenCalled()
})

test('失敗したらエラーを出し、再読み込みで取り直す', async () => {
  mockFetch([{ status: 500, body: {} }, { status: 200, body: FUNNEL }])
  render(<JobHuntingStatusSummary />)

  expect(await screen.findByRole('alert')).toHaveTextContent('就活状況を読み込めませんでした')
  fireEvent.click(screen.getByRole('button', { name: '再読み込み' }))
  expect(await screen.findByText('12人')).toBeInTheDocument()
})

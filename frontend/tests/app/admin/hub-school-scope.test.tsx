/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/page-content'

// SOCAIAGENT-1054: 教員の入口で学校を選び、就活状況と対応が必要な学生をその学校で数える。

jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace: jest.fn() }),
}))
jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'teacher@example.com', is_staff: true }),
    getAdminFetchHeaders: () => ({}),
  },
}))
// 面接動画の保存期間カードは本件の対象外
jest.mock('@/components/admin/InterviewVideoRetentionCard', () => ({
  InterviewVideoRetentionCard: () => null,
}))

const originalFetch = global.fetch
const SCHOOL_A = { id: 5, organization_id: 1, name: '合成第一校', status: 'active' }
const SCHOOL_B = { id: 7, organization_id: 1, name: '合成第二校', status: 'active' }

const ok = (body: unknown) => ({
  ok: true, status: 200, json: async () => body, text: async () => JSON.stringify(body),
})

function mockApi(access: { restricted: boolean; schools: typeof SCHOOL_A[] }, accessPromise?: Promise<unknown>) {
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
    const url = String(input)
    if (url === '/api/admin/me/school-access') return accessPromise ? accessPromise : ok(access)
    if (url.startsWith('/api/admin/dashboard/funnel')) {
      return ok({ funnel: { students: 3, stages: [{ stage: 'applied', reached: 1 }, { stage: 'offered', reached: 0 }] } })
    }
    if (url.includes('tendency-analysis')) {
      return ok({ total: 1, students: [{ name: '合成学生', email: 's@example.com' }] })
    }
    return ok({ companies: [] })
  })
}

const cardUrls = () => jest.mocked(global.fetch).mock.calls
  .map(([url]) => String(url))
  .filter((url) => url.includes('/dashboard/funnel') || url.includes('tendency-analysis'))
const schoolIdOf = (url: string) => new URL(url, 'http://localhost').searchParams.get('school_id')

afterEach(() => {
  global.fetch = originalFetch
})

test('担当2校: 初期は1校目で数え、2校目を選ぶと両カードを2校目で取り直す', async () => {
  mockApi({ restricted: true, schools: [SCHOOL_A, SCHOOL_B] })
  render(<PageContent />)

  expect(await screen.findByText('対象: 合成第一校')).toBeInTheDocument()
  await waitFor(() => expect(cardUrls()).toHaveLength(4))
  expect(cardUrls().map(schoolIdOf)).toEqual(['5', '5', '5', '5'])

  fireEvent.mouseDown(screen.getByRole('combobox', { name: '学校' }))
  fireEvent.click(await screen.findByRole('option', { name: '合成第二校' }))

  expect(await screen.findByText('対象: 合成第二校')).toBeInTheDocument()
  await waitFor(() => expect(cardUrls()).toHaveLength(8))
  expect(cardUrls().slice(4).map(schoolIdOf)).toEqual(['7', '7', '7', '7'])

  const links = await screen.findAllByRole('link', { name: '該当する学生を一覧で見る' })
  for (const link of links) {
    expect(new URL(link.getAttribute('href') ?? '', 'http://localhost').searchParams.get('school_id')).toBe('7')
  }
  expect(links[0].getAttribute('href')).toMatch(/^\/admin\/student-insights\?inactive_days=14&/)
})

test('担当1校: 選択は出さず学校名を出す', async () => {
  mockApi({ restricted: true, schools: [SCHOOL_A] })
  render(<PageContent />)

  expect(await screen.findByText('対象: 合成第一校')).toBeInTheDocument()
  expect(screen.queryByRole('combobox', { name: '学校' })).not.toBeInTheDocument()
  await waitFor(() => expect(cardUrls()).toHaveLength(4))
  expect(cardUrls().map(schoolIdOf)).toEqual(['5', '5', '5', '5'])
})

test('システム管理者: school_id を付けずに全学校で数える', async () => {
  mockApi({ restricted: false, schools: [SCHOOL_A] })
  render(<PageContent />)

  expect(await screen.findByText('対象: 全学校')).toBeInTheDocument()
  await waitFor(() => expect(cardUrls()).toHaveLength(4))
  expect(cardUrls().map(schoolIdOf)).toEqual([null, null, null, null])
  const links = await screen.findAllByRole('link', { name: '該当する学生を一覧で見る' })
  expect(links[0].getAttribute('href')).not.toContain('school_id')
})

test('学校が決まる前はカードを取得しない', async () => {
  mockApi({ restricted: true, schools: [] }, new Promise(() => {}))
  render(<PageContent />)

  const summary = await screen.findByRole('region', { name: '就活状況' })
  expect(within(summary).getByRole('status', { name: '就活状況を読み込み中' })).toBeInTheDocument()
  await new Promise((r) => setTimeout(r, 20))
  expect(cardUrls()).toEqual([])
})

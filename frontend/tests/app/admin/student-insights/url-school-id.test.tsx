/**
 * @jest-environment jsdom
 */
import { render, waitFor } from '@testing-library/react'
import PageContent from '@/app/admin/student-insights/page-content'

// SOCAIAGENT-1054: 教員の入口の条件リンク（?…&school_id=）から来たら、その学校で一覧を開く。

jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace: jest.fn() }),
}))
jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'teacher@example.com', is_admin: true }),
    getAdminFetchHeaders: () => ({}),
  },
}))

const originalFetch = global.fetch
const schools = [
  { id: 5, organization_id: 1, name: '合成第一校', status: 'active' },
  { id: 7, organization_id: 1, name: '合成第二校', status: 'active' },
]

afterEach(() => {
  global.fetch = originalFetch
  window.history.replaceState(null, '', '/')
})

test.each([
  ['担当校の school_id はそのまま使う', '7', '7'],
  ['担当外の school_id は使わず1校目にする', '99', '5'],
])('%s', async (_, urlSchoolId, expected) => {
  window.history.replaceState(null, '', `/admin/student-insights?inactive_days=14&school_id=${urlSchoolId}`)
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
    if (String(input) === '/api/admin/me/school-access') {
      return { ok: true, status: 200, text: async () => JSON.stringify({ restricted: true, schools }) }
    }
    return { ok: true, status: 200, text: async () => JSON.stringify({ students: [], total: 0 }) }
  })

  render(<PageContent />)

  await waitFor(() => expect(jest.mocked(global.fetch).mock.calls.length).toBeGreaterThan(1))
  const tendencyUrls = jest.mocked(global.fetch).mock.calls
    .map(([url]) => String(url))
    .filter((url) => url.includes('tendency-analysis'))
  expect(tendencyUrls.length).toBeGreaterThan(0)
  const paramsList = tendencyUrls.map((url) => new URL(url, 'http://localhost').searchParams)
  // 学校は全体件数の取得（SOCAIAGENT-1043、条件なし limit=1）も含めて全呼び出しで維持する
  for (const params of paramsList) expect(params.get('school_id')).toBe(expected)
  // 絞り込み条件は一覧の取得にだけ付く
  expect(paramsList.some((params) => params.get('inactive_days') === '14')).toBe(true)
})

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
  for (const url of tendencyUrls) {
    const params = new URL(url, 'http://localhost').searchParams
    expect(params.get('school_id')).toBe(expected)
    expect(params.get('inactive_days')).toBe('14')
  }
})

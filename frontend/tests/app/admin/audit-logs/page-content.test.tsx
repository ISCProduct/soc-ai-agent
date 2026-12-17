/**
 * @jest-environment jsdom
 */
import { render, screen } from '@testing-library/react'
import PageContent from '@/app/admin/audit-logs/page-content'

jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace: jest.fn() }),
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
    getAdminFetchHeaders: () => ({}),
  },
}))

jest.mock('@/lib/admin/use-require-platform-admin', () => ({
  useRequirePlatformAdmin: () => true,
}))

function mockLogs(createdAt: string) {
  global.fetch = jest.fn().mockResolvedValue({
    ok: true,
    json: async () => ({
      logs: [{ id: 1, action: 'x', target_type: 'user', target_id: 7, created_at: createdAt }],
    }),
  }) as unknown as typeof fetch
}

describe('監査ログの日時', () => {
  const originalFetch = global.fetch
  afterEach(() => {
    global.fetch = originalFetch
  })

  it('日時を整形して表示する', async () => {
    const raw = '2026-11-30T05:12:33.123456Z'
    mockLogs(raw)
    render(<PageContent />)
    expect(await screen.findByText('2026/11/30 14:12:33')).toBeInTheDocument()
    expect(screen.queryByText(raw)).not.toBeInTheDocument()
  })

  it('日時が不正でも Invalid Date と出ない', async () => {
    mockLogs('foo')
    render(<PageContent />)
    expect(await screen.findByText('foo')).toBeInTheDocument()
    expect(screen.queryByText('Invalid Date')).not.toBeInTheDocument()
  })
})

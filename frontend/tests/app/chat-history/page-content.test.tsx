/**
 * @jest-environment jsdom
 */
/**
 * チャット履歴の見出しに内部の ID を出さない（SOCAIAGENT-1017）。始めた日時で見分ける。
 */
import { render, screen } from '@testing-library/react'
import PageContent from '@/app/chat-history/page-content'
import { authService } from '@/lib/auth'

jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: jest.fn(), replace: jest.fn() }),
}))
jest.mock('@/lib/auth', () => ({
  ...jest.requireActual('@/lib/auth'),
  authService: { getStoredUser: jest.fn(), getUserFetchHeaders: jest.fn(() => ({})) },
}))

const mockUser = authService.getStoredUser as jest.MockedFunction<typeof authService.getStoredUser>

const session = {
  session_id: 'abcdef12-3456-7890-abcd-ef1234567890',
  user_id: 1,
  started_at: '2026-11-01T01:00:00Z',
  last_message_at: '2026-11-01T02:00:00Z',
  message_count: 4,
}

describe('チャット履歴の見出し', () => {
  const originalFetch = global.fetch

  beforeEach(() => {
    mockUser.mockReturnValue({ user_id: 1, email: 'a@example.com', name: 'A', is_guest: false })
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      status: 200,
      json: async () => ({ data: [session] }),
    }) as unknown as typeof fetch
  })

  afterEach(() => {
    global.fetch = originalFetch
  })

  it('始めた日時（日本時間）の相談として出し、セッション ID は出さない', async () => {
    render(<PageContent />)
    const heading = await screen.findByText(/の相談$/)
    expect(heading).toHaveTextContent('2026/11/01 10:00 の相談')
    expect(screen.queryByText(/セッション/)).not.toBeInTheDocument()
    expect(document.body.textContent).not.toContain('abcdef12')
  })

  it('始めた日時は見出しにだけ出し、下の行に重ねて出さない（最終更新は出す）', async () => {
    render(<PageContent />)
    await screen.findByText(/の相談$/)
    expect(document.body.textContent).not.toContain('開始:')
    expect(document.body.textContent?.split('2026/11/01 10:00').length).toBe(2)
    expect(screen.getByText(/最終更新: 2026\/11\/01 11:00/)).toBeInTheDocument()
  })
})

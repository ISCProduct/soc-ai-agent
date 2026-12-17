/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import PageContent from '@/app/interview/page-content'
import { INTERVIEW_LOBBY_DRAFT_KEY } from '@/app/interview/lobbyDraft'

// #2274: 面接ページでの履歴書の参照の配線。
// ロビーには「表示するか」と「チェックの状態」を、面接（送信）には「表示中かつチェックあり」だけを渡す。

const mockRouter = { push: jest.fn(), replace: jest.fn(), back: jest.fn() }
const mockSearchParams = new URLSearchParams()
const mockUser = { user_id: 1, name: 'テスト' }
const mockMedia = { stopStream: jest.fn() }
jest.mock('next/navigation', () => ({
  useRouter: () => mockRouter,
  useSearchParams: () => mockSearchParams,
}))
jest.mock('@/lib/auth', () => ({
  authService: { getStoredUser: () => mockUser, getUserFetchHeaders: () => ({}) },
}))
jest.mock('@/lib/interview/live2d-loader', () => ({ preloadLive2D: jest.fn() }))
jest.mock('@/app/interview/hooks/useInterviewMedia', () => ({ useInterviewMedia: () => mockMedia }))

/** useInterviewSession に渡った resumeReference（面接の送信に使う値）を記録する */
const sent: (boolean | undefined)[] = []
jest.mock('@/app/interview/hooks/useInterviewSession', () => ({
  useInterviewSession: (args: { resumeReference?: boolean }) => {
    sent.push(args.resumeReference)
    return { totalQuestionCount: 3, questionElapsedSeconds: 0, partialAi: '' }
  },
}))
jest.mock('@/app/interview/components/LobbyScreen', () => ({
  __esModule: true,
  default: (p: { resumeReferenceVisible?: boolean; resumeReference?: boolean; onResumeReferenceChange?: (v: boolean) => void }) => (
    <div data-testid="lobby" data-visible={String(p.resumeReferenceVisible)} data-checked={String(p.resumeReference)}>
      <button type="button" onClick={() => p.onResumeReferenceChange?.(false)}>参照しない</button>
    </div>
  ),
}))

const ok = (body: unknown) => Promise.resolve({ ok: true, status: 200, json: async () => body } as Response)

function mockFetch(hasDocument: boolean | 'hold') {
  global.fetch = jest.fn((input: RequestInfo | URL) => {
    const url = String(input)
    if (url.startsWith('/api/resume/status')) {
      if (hasDocument === 'hold') return new Promise<Response>(() => {})
      return ok({ has_document: hasDocument, latest_score: null, needs_attention: false })
    }
    if (url.startsWith('/api/schedule')) return ok([])
    if (url.includes('/job-positions')) return ok({ positions: [] })
    if (url.startsWith('/api/companies?')) return ok({ companies: [{ id: 1, name: 'A社' }] })
    return ok({ style_tags: [], top_questions: [] })
  }) as unknown as typeof fetch
}

async function openLobby() {
  window.sessionStorage.setItem(INTERVIEW_LOBBY_DRAFT_KEY, JSON.stringify({
    company: { id: 1, name: 'A社' }, positionId: 'engineer', positionCategory: 'general', stage: '',
  }))
  render(<PageContent />)
  return screen.findByTestId('lobby')
}

describe('面接ページ: 履歴書の参照の配線', () => {
  const originalFetch = global.fetch
  beforeEach(() => { sent.length = 0; window.sessionStorage.clear() })
  afterEach(() => { global.fetch = originalFetch })

  it('履歴書があれば表示し、チェックありのまま面接に true を渡す', async () => {
    mockFetch(true)
    const lobby = await openLobby()
    await waitFor(() => expect(lobby).toHaveAttribute('data-visible', 'true'))
    expect(lobby).toHaveAttribute('data-checked', 'true')
    expect(sent.at(-1)).toBe(true)
  })

  it('チェックを外したら面接に false を渡す', async () => {
    mockFetch(true)
    const lobby = await openLobby()
    await waitFor(() => expect(lobby).toHaveAttribute('data-visible', 'true'))
    fireEvent.click(screen.getByRole('button', { name: '参照しない' }))
    await waitFor(() => expect(sent.at(-1)).toBe(false))
    expect(screen.getByTestId('lobby')).toHaveAttribute('data-checked', 'false')
  })

  it('取得中・未登録では表示せず、面接に true を渡さない', async () => {
    mockFetch('hold')
    const lobby = await openLobby()
    expect(lobby).toHaveAttribute('data-visible', 'false')
    expect(sent.at(-1)).toBe(false)
  })

  it('未登録なら表示せず、面接に true を渡さない', async () => {
    mockFetch(false)
    await openLobby()
    await waitFor(() => expect(global.fetch).toHaveBeenCalledWith('/api/resume/status', expect.anything()))
    await new Promise((r) => setTimeout(r, 20))
    expect(screen.getByTestId('lobby')).toHaveAttribute('data-visible', 'false')
    expect(sent.at(-1)).toBe(false)
  })
})

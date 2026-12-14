/**
 * @jest-environment jsdom
 */
/**
 * 面接履歴のセッションカードを、キーボードと読み上げで開けるようにする（SOCAIAGENT-796）。
 * カードは button になり、選択中は aria-current="true"（現在の項目）になる。
 */
import { act, fireEvent, render, screen } from '@testing-library/react'
import PageContent from '@/app/interview/history/page-content'
import { authService, type User } from '@/lib/auth'
import { interviewApi, type InterviewDetail } from '@/lib/interview'

jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: jest.fn(), replace: jest.fn() }),
}))
jest.mock('@/lib/auth', () => ({
  ...jest.requireActual('@/lib/auth'),
  authService: { getStoredUser: jest.fn() },
}))
jest.mock('@/lib/interview', () => ({
  ...jest.requireActual('@/lib/interview'),
  interviewApi: { listSessions: jest.fn(), getTrend: jest.fn(), getDetail: jest.fn(), listPlayback: jest.fn() },
}))
jest.mock('@/components/interview/InterviewTrendChart', () => () => <div />)
jest.mock('@/app/interview/components/InterviewSummary', () => () => <div>総評</div>)

const mockUser = authService.getStoredUser as jest.MockedFunction<typeof authService.getStoredUser>
const mockList = interviewApi.listSessions as jest.MockedFunction<typeof interviewApi.listSessions>
const mockTrend = interviewApi.getTrend as jest.MockedFunction<typeof interviewApi.getTrend>
const mockDetail = interviewApi.getDetail as jest.MockedFunction<typeof interviewApi.getDetail>
const mockPlayback = interviewApi.listPlayback as jest.MockedFunction<typeof interviewApi.listPlayback>

const user: User = { user_id: 1, email: 'a@example.com', name: 'A', is_guest: false }
const session = {
  id: 1,
  user_id: 1,
  status: 'finished',
  language: 'ja',
  estimated_cost_usd: 0,
  template_version: 'v1',
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}
const detail: InterviewDetail = {
  session,
  utterances: [],
  report: {
    session_id: 1,
    summary_text: '',
    scores_json: '{}',
    evidence_json: '{}',
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
  },
}

describe('面接履歴のカードのキーボード操作', () => {
  beforeEach(() => {
    jest.clearAllMocks()
    mockUser.mockReturnValue(user)
    mockList.mockResolvedValue({ sessions: [session], total: 1 })
    mockTrend.mockResolvedValue([])
    mockDetail.mockResolvedValue(detail)
    mockPlayback.mockResolvedValue({ videos: [], cues: [], anchor: 'session_started_at' })
  })

  it('セッションのカードは button で、押すと詳細を取りに行く', async () => {
    render(<PageContent />)
    const card = await screen.findByRole('button', { name: /面接セッション #1/ })
    expect(card.tagName).toBe('BUTTON')
    await act(async () => { fireEvent.click(card) })
    expect(mockDetail).toHaveBeenCalledWith(1, 1)
  })

  it('選択中のカードは現在の項目になる', async () => {
    render(<PageContent />)
    const card = await screen.findByRole('button', { name: /面接セッション #1/ })
    expect(card).not.toHaveAttribute('aria-current')
    await act(async () => { fireEvent.click(card) })
    expect(screen.getByRole('button', { name: /面接セッション #1/ })).toHaveAttribute('aria-current', 'true')
  })
})

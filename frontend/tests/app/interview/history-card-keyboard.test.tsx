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
  company_name: '企業1',
  position: 'エンジニア',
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
    const card = await screen.findByRole('button', { name: /企業1・エンジニアの練習/ })
    expect(card.tagName).toBe('BUTTON')
    await act(async () => { fireEvent.click(card) })
    expect(mockDetail).toHaveBeenCalledWith(1, 1)
  })

  it('カードには内部の ID も推定コストも出さない（SOCAIAGENT-1017）', async () => {
    render(<PageContent />)
    const card = await screen.findByRole('button', { name: /企業1・エンジニアの練習/ })
    expect(card.textContent).not.toMatch(/#\d/)
    expect(card.textContent).not.toContain('$')
    expect(screen.queryByText('推定コスト')).not.toBeInTheDocument()
    expect(screen.queryByText(/面接セッション/)).not.toBeInTheDocument()
  })

  it('企業名も職種も無い記録は「面接練習」と出す（SOCAIAGENT-1017）', async () => {
    mockList.mockResolvedValue({ sessions: [{ ...session, company_name: '', position: '' }], total: 1 })
    render(<PageContent />)
    expect(await screen.findByRole('button', { name: /面接練習/ })).toBeInTheDocument()
  })

  it('長い企業名の見出しは折り返して、カードからはみ出さない（SOCAIAGENT-1017）', async () => {
    const longName = 'とても長い名前の株式会社'.repeat(6)
    mockList.mockResolvedValue({ sessions: [{ ...session, company_name: longName }], total: 1 })
    render(<PageContent />)
    const title = await screen.findByText(`${longName}・エンジニアの練習`)
    expect(title).toHaveStyle({ overflowWrap: 'anywhere', minWidth: '0' })
  })

  it('選択中のカードは現在の項目になる', async () => {
    render(<PageContent />)
    const card = await screen.findByRole('button', { name: /企業1・エンジニアの練習/ })
    expect(card).not.toHaveAttribute('aria-current')
    await act(async () => { fireEvent.click(card) })
    expect(screen.getByRole('button', { name: /企業1・エンジニアの練習/ })).toHaveAttribute('aria-current', 'true')
  })
})

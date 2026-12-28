/**
 * @jest-environment jsdom
 */
/**
 * 面接履歴で、レポートが無い完了済み面接を「生成中」のままにしない（SOCAIAGENT-1062）。
 */
import { act, fireEvent, render, screen } from '@testing-library/react'
import PageContent from '@/app/interview/history/page-content'
import { HISTORY_REPORT_RETRY_FAILED_MESSAGE, HISTORY_REPORT_STALE_MS } from '@/app/interview/historyReport'
import { authService, type User } from '@/lib/auth'
import { interviewApi, type InterviewDetail, type InterviewSession } from '@/lib/interview'
import { UserFacingApiError } from '@/lib/user-facing-error'

jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: jest.fn(), replace: jest.fn() }),
}))
jest.mock('@/lib/auth', () => ({
  ...jest.requireActual('@/lib/auth'),
  authService: { getStoredUser: jest.fn() },
}))
jest.mock('@/lib/interview', () => ({
  ...jest.requireActual('@/lib/interview'),
  interviewApi: {
    listSessions: jest.fn(),
    getTrend: jest.fn(),
    getDetail: jest.fn(),
    listPlayback: jest.fn(),
    regenerateReport: jest.fn(),
  },
}))
jest.mock('@/components/interview/InterviewTrendChart', () => () => <div />)
jest.mock('@/app/interview/components/InterviewSummary', () => () => <div>総評</div>)

const mockUser = authService.getStoredUser as jest.MockedFunction<typeof authService.getStoredUser>
const mockList = interviewApi.listSessions as jest.MockedFunction<typeof interviewApi.listSessions>
const mockTrend = interviewApi.getTrend as jest.MockedFunction<typeof interviewApi.getTrend>
const mockDetail = interviewApi.getDetail as jest.MockedFunction<typeof interviewApi.getDetail>
const mockPlayback = interviewApi.listPlayback as jest.MockedFunction<typeof interviewApi.listPlayback>
const mockRegenerate = interviewApi.regenerateReport as jest.MockedFunction<typeof interviewApi.regenerateReport>

const user: User = { user_id: 1, email: 'a@example.com', name: 'A', is_guest: false }
const NOW = Date.parse('2026-12-28T12:00:00Z')

function session(overrides: Partial<InterviewSession> = {}): InterviewSession {
  return {
    id: 1,
    user_id: 1,
    status: 'finished',
    language: 'ja',
    estimated_cost_usd: 0,
    template_version: 'v1',
    created_at: '2026-12-28T11:00:00Z',
    updated_at: '2026-12-28T11:00:00Z',
    ended_at: new Date(NOW - HISTORY_REPORT_STALE_MS - 60_000).toISOString(),
    company_name: '企業1',
    position: 'エンジニア',
    ...overrides,
  }
}

function detailOf(s: InterviewSession, report?: InterviewDetail['report']): InterviewDetail {
  return { session: s, utterances: [], report }
}

async function openSession() {
  render(<PageContent />)
  const card = await screen.findByRole('button', { name: /企業1・エンジニアの練習/ })
  await act(async () => { fireEvent.click(card) })
}

describe('面接履歴のレポート失敗と再生成', () => {
  beforeEach(() => {
    jest.useFakeTimers()
    jest.setSystemTime(NOW)
    jest.clearAllMocks()
    mockUser.mockReturnValue(user)
    mockTrend.mockResolvedValue([])
    mockPlayback.mockResolvedValue({ videos: [], cues: [], anchor: 'session_started_at' })
  })

  afterEach(() => {
    jest.useRealTimers()
  })

  it('終了から10分未満でレポートが無ければ生成中と出す', async () => {
    const s = session({ ended_at: new Date(NOW - 9 * 60_000).toISOString() })
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValue(detailOf(s))
    await openSession()
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    expect(screen.queryByRole('button', { name: 'もう一度作る' })).not.toBeInTheDocument()
  })

  it('終了から10分以上でレポートが無ければ失敗と再生成ボタンを出す', async () => {
    const s = session()
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValue(detailOf(s))
    await openSession()
    expect(await screen.findByRole('alert')).toHaveTextContent('レポートを作れませんでした')
    expect(screen.getByRole('button', { name: 'もう一度作る' })).toBeEnabled()
  })

  it('未終了の面接は従来どおり終了後に作ると出す', async () => {
    const s = session({ status: 'in_progress', ended_at: undefined })
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValue(detailOf(s))
    await openSession()
    expect(await screen.findByRole('status')).toHaveTextContent('レポートは面接終了後に生成されます。')
  })

  it('もう一度作るを押すと再生成し、生成中に切り替えて詳細を取り直す', async () => {
    const s = session()
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValue(detailOf(s))
    let release!: () => void
    mockRegenerate.mockReturnValue(new Promise<void>((resolve) => { release = resolve }))
    await openSession()
    const button = await screen.findByRole('button', { name: 'もう一度作る' })
    await act(async () => { fireEvent.click(button) })
    expect(button).toBeDisabled()
    await act(async () => { release() })
    expect(mockRegenerate).toHaveBeenCalledWith(1, 1)
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')

    mockDetail.mockResolvedValue(detailOf(s, {
      session_id: 1,
      summary_text: 'できた',
      scores_json: '{}',
      evidence_json: '{}',
      created_at: '2026-12-28T12:00:00Z',
      updated_at: '2026-12-28T12:00:00Z',
    }))
    await act(async () => { jest.advanceTimersByTime(10_000) })
    expect(await screen.findByText('総評')).toBeInTheDocument()
  })

  it('再生成が失敗したら時間をおいて再試行するよう出し、ボタンは再び押せる', async () => {
    const s = session()
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValue(detailOf(s))
    mockRegenerate.mockRejectedValue(new UserFacingApiError('queue', 503))
    await openSession()
    await act(async () => { fireEvent.click(await screen.findByRole('button', { name: 'もう一度作る' })) })
    expect(await screen.findByText(HISTORY_REPORT_RETRY_FAILED_MESSAGE)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'もう一度作る' })).toBeEnabled()
  })

  it('画面を離れるとポーリングを止める', async () => {
    const s = session()
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValue(detailOf(s))
    mockRegenerate.mockResolvedValue()
    const view = render(<PageContent />)
    const card = await screen.findByRole('button', { name: /企業1・エンジニアの練習/ })
    await act(async () => { fireEvent.click(card) })
    await act(async () => { fireEvent.click(await screen.findByRole('button', { name: 'もう一度作る' })) })
    const callsAfterRetry = mockDetail.mock.calls.length
    view.unmount()
    await act(async () => { jest.advanceTimersByTime(20_000) })
    expect(mockDetail.mock.calls.length).toBe(callsAfterRetry)
  })
})

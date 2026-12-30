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
    sessionStorage.clear()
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

  it('別の面接を開いたあとに届いた古い詳細で、表示中の内容を上書きしない', async () => {
    const first = session({ ended_at: new Date(NOW - 9 * 60_000).toISOString() })
    const second = session({ id: 2, company_name: '企業2', position: '営業', status: 'in_progress', ended_at: undefined })
    mockList.mockResolvedValue({ sessions: [first, second], total: 2 })
    let releaseStale!: (detail: InterviewDetail) => void
    mockDetail.mockImplementation((id: number) => {
      if (id === 2) return Promise.resolve(detailOf(second))
      if (mockDetail.mock.calls.filter((call) => call[0] === 1).length === 1) return Promise.resolve(detailOf(first))
      return new Promise((resolve) => { releaseStale = resolve })
    })
    render(<PageContent />)
    const firstCard = await screen.findByRole('button', { name: /企業1・エンジニアの練習/ })
    await act(async () => { fireEvent.click(firstCard) })
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    await act(async () => { jest.advanceTimersByTime(10_000) })
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: /企業2・営業の練習/ })) })
    expect(await screen.findByRole('status')).toHaveTextContent('レポートは面接終了後に生成されます。')
    await act(async () => { releaseStale(detailOf(first, {
      session_id: 1,
      summary_text: 'できた',
      scores_json: '{}',
      evidence_json: '{}',
      created_at: '2026-12-28T12:00:00Z',
      updated_at: '2026-12-28T12:00:00Z',
    })) })
    expect(screen.queryByText('総評')).not.toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('レポートは面接終了後に生成されます。')
  })

  it('別の面接を見て戻っても、再投入から10分未満なら生成中のまま取り直す', async () => {
    const first = session()
    const second = session({ id: 2, company_name: '企業2', position: '営業' })
    mockList.mockResolvedValue({ sessions: [first, second], total: 2 })
    mockDetail.mockImplementation(async (id: number) => detailOf(id === 2 ? second : first))
    mockRegenerate.mockResolvedValue()
    render(<PageContent />)
    const firstCard = await screen.findByRole('button', { name: /企業1・エンジニアの練習/ })
    await act(async () => { fireEvent.click(firstCard) })
    await act(async () => { fireEvent.click(await screen.findByRole('button', { name: 'もう一度作る' })) })
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: /企業2・営業の練習/ })) })
    expect(await screen.findByRole('alert')).toHaveTextContent('レポートを作れませんでした')
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: /企業1・エンジニアの練習/ })) })
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    const callsAfterReturn = mockDetail.mock.calls.length
    await act(async () => { jest.advanceTimersByTime(10_000) })
    expect(mockDetail.mock.calls.length).toBeGreaterThan(callsAfterReturn)
  })

  it('詳細取得がポーリング間隔より遅くても、届いたレポートを表示する', async () => {
    const s = session({ ended_at: new Date(NOW - 9 * 60_000).toISOString() })
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValueOnce(detailOf(s))
    mockDetail.mockImplementation(() => new Promise((resolve) => {
      window.setTimeout(() => resolve(detailOf(s, {
        session_id: 1,
        summary_text: 'できた',
        scores_json: '{}',
        evidence_json: '{}',
        created_at: '2026-12-28T12:00:00Z',
        updated_at: '2026-12-28T12:00:00Z',
      })), 15_000)
    }))
    await openSession()
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    await act(async () => { jest.advanceTimersByTime(10_000) })
    await act(async () => { jest.advanceTimersByTime(10_000) })
    await act(async () => { jest.advanceTimersByTime(5_000) })
    expect(await screen.findByText('総評')).toBeInTheDocument()
  })

  it('再投入の応答前に別の面接へ移って戻っても、202のあと生成中になる', async () => {
    const first = session()
    const second = session({ id: 2, company_name: '企業2', position: '営業' })
    mockList.mockResolvedValue({ sessions: [first, second], total: 2 })
    mockDetail.mockImplementation(async (id: number) => detailOf(id === 2 ? second : first))
    let release!: () => void
    mockRegenerate.mockReturnValue(new Promise<void>((resolve) => { release = resolve }))
    render(<PageContent />)
    const firstCard = await screen.findByRole('button', { name: /企業1・エンジニアの練習/ })
    await act(async () => { fireEvent.click(firstCard) })
    await act(async () => { fireEvent.click(await screen.findByRole('button', { name: 'もう一度作る' })) })
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: /企業2・営業の練習/ })) })
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: /企業1・エンジニアの練習/ })) })
    expect(await screen.findByRole('alert')).toHaveTextContent('レポートを作れませんでした')
    await act(async () => { release() })
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
  })

  it('詳細の応答が遅くても、取り直しは10秒間隔のまま進む', async () => {
    const s = session({ ended_at: new Date(NOW - 9 * 60_000).toISOString() })
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValueOnce(detailOf(s))
    mockDetail.mockImplementation(() => new Promise((resolve) => {
      window.setTimeout(() => resolve(detailOf(s)), 5_000)
    }))
    await openSession()
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    await act(async () => { jest.advanceTimersByTime(10_000) })
    await act(async () => { jest.advanceTimersByTime(5_000) })
    const callsAfterFirstPoll = mockDetail.mock.calls.length
    await act(async () => { jest.advanceTimersByTime(5_000) })
    expect(mockDetail.mock.calls.length).toBeGreaterThan(callsAfterFirstPoll)
  })

  it('詳細の応答が15秒かかっても、取り直しは10秒ごとに始める', async () => {
    const s = session({ ended_at: new Date(NOW - 9 * 60_000).toISOString() })
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValueOnce(detailOf(s))
    mockDetail.mockImplementation(() => new Promise((resolve) => {
      window.setTimeout(() => resolve(detailOf(s)), 15_000)
    }))
    await openSession()
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    await act(async () => { jest.advanceTimersByTime(10_000) })
    const callsAfterFirstPoll = mockDetail.mock.calls.length
    await act(async () => { jest.advanceTimersByTime(10_000) })
    expect(mockDetail.mock.calls.length).toBeGreaterThan(callsAfterFirstPoll)
  })

  it('再投入のあと再読み込みしても、10分未満なら生成中のままにする', async () => {
    const s = session()
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValue(detailOf(s))
    mockRegenerate.mockResolvedValue()
    const view = render(<PageContent />)
    const card = await screen.findByRole('button', { name: /企業1・エンジニアの練習/ })
    await act(async () => { fireEvent.click(card) })
    await act(async () => { fireEvent.click(await screen.findByRole('button', { name: 'もう一度作る' })) })
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    view.unmount()
    render(<PageContent />)
    const cardAgain = await screen.findByRole('button', { name: /企業1・エンジニアの練習/ })
    await act(async () => { fireEvent.click(cardAgain) })
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    expect(screen.queryByRole('button', { name: 'もう一度作る' })).not.toBeInTheDocument()
  })

  it('再投入中に別の面接へ移って戻っても、送信中はボタンを押せない', async () => {
    const first = session()
    const second = session({ id: 2, company_name: '企業2', position: '営業' })
    mockList.mockResolvedValue({ sessions: [first, second], total: 2 })
    mockDetail.mockImplementation(async (id: number) => detailOf(id === 2 ? second : first))
    let rejectRetry!: (error: Error) => void
    mockRegenerate.mockReturnValue(new Promise<void>((_resolve, reject) => { rejectRetry = reject }))
    render(<PageContent />)
    const firstCard = await screen.findByRole('button', { name: /企業1・エンジニアの練習/ })
    await act(async () => { fireEvent.click(firstCard) })
    const retry = await screen.findByRole('button', { name: 'もう一度作る' })
    await act(async () => { fireEvent.click(retry) })
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: /企業2・営業の練習/ })) })
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: /企業1・エンジニアの練習/ })) })
    expect(await screen.findByRole('button', { name: 'もう一度作る' })).toBeDisabled()
    await act(async () => { rejectRetry(new UserFacingApiError('queue', 503)) })
    expect(await screen.findByText(HISTORY_REPORT_RETRY_FAILED_MESSAGE)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'もう一度作る' })).toBeEnabled()
  })

  it('再生成の応答が遅くても、押してから10分で届かなければ失敗に戻す', async () => {
    const s = session()
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValue(detailOf(s))
    let release!: () => void
    mockRegenerate.mockReturnValue(new Promise<void>((resolve) => { release = resolve }))
    await openSession()
    const button = await screen.findByRole('button', { name: 'もう一度作る' })
    await act(async () => { fireEvent.click(button) })
    await act(async () => { jest.advanceTimersByTime(2 * 60_000) })
    await act(async () => { release() })
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    // 応答までの2分を含めて、押下から10分
    await act(async () => { jest.advanceTimersByTime(8 * 60_000) })
    expect(await screen.findByRole('alert')).toHaveTextContent('レポートを作れませんでした')
    expect(screen.getByRole('button', { name: 'もう一度作る' })).toBeEnabled()
  })

  it('再生成の応答が9秒遅れても、押してから10分で失敗表示に戻す', async () => {
    const s = session()
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValue(detailOf(s))
    let release!: () => void
    mockRegenerate.mockReturnValue(new Promise<void>((resolve) => { release = resolve }))
    await openSession()
    const button = await screen.findByRole('button', { name: 'もう一度作る' })
    await act(async () => { fireEvent.click(button) })
    await act(async () => { jest.advanceTimersByTime(9_000) })
    await act(async () => { release() })
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    // 取り直し間隔の途中でも、押下から10分ちょうどで失敗へ戻す
    await act(async () => { jest.advanceTimersByTime(HISTORY_REPORT_STALE_MS - 9_000) })
    expect(await screen.findByRole('alert')).toHaveTextContent('レポートを作れませんでした')
  })

  it('取り直しが止まったまま失敗したあと、再投入すると詳細を取り直す', async () => {
    const s = session({ ended_at: new Date(NOW - 9 * 60_000).toISOString() })
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValueOnce(detailOf(s))
    mockDetail.mockImplementationOnce(() => new Promise(() => {}))
    await openSession()
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    await act(async () => { jest.advanceTimersByTime(10_000) })
    await act(async () => { jest.advanceTimersByTime(50_000) })
    expect(await screen.findByRole('alert')).toHaveTextContent('レポートを作れませんでした')
    mockRegenerate.mockResolvedValue()
    mockDetail.mockResolvedValue(detailOf(s, {
      session_id: 1,
      summary_text: 'できた',
      scores_json: '{}',
      evidence_json: '{}',
      created_at: '2026-12-28T12:00:00Z',
      updated_at: '2026-12-28T12:00:00Z',
    }))
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'もう一度作る' })) })
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    await act(async () => { jest.advanceTimersByTime(10_000) })
    expect(await screen.findByText('総評')).toBeInTheDocument()
  })

  it('期限直前に始めた取得でレポートが期限後に届いても表示する', async () => {
    const s = session({ ended_at: new Date(NOW - HISTORY_REPORT_STALE_MS + 15_000).toISOString() })
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValueOnce(detailOf(s))
    mockDetail.mockImplementationOnce(() => new Promise((resolve) => {
      window.setTimeout(() => resolve(detailOf(s, {
        session_id: 1,
        summary_text: 'できた',
        scores_json: '{}',
        evidence_json: '{}',
        created_at: '2026-12-28T12:00:00Z',
        updated_at: '2026-12-28T12:00:00Z',
      })), 10_000)
    }))
    await openSession()
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    await act(async () => { jest.advanceTimersByTime(10_000) })
    await act(async () => { jest.advanceTimersByTime(5_000) })
    await act(async () => { jest.advanceTimersByTime(5_000) })
    expect(await screen.findByText('総評')).toBeInTheDocument()
  })

  it('詳細取得が止まったら、次の間隔で取り直してレポートを出す', async () => {
    const s = session({ ended_at: new Date(NOW - 9 * 60_000).toISOString() })
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValueOnce(detailOf(s))
    mockDetail.mockImplementationOnce(() => new Promise(() => {}))
    mockDetail.mockResolvedValue(detailOf(s, {
      session_id: 1,
      summary_text: 'できた',
      scores_json: '{}',
      evidence_json: '{}',
      created_at: '2026-12-28T12:00:00Z',
      updated_at: '2026-12-28T12:00:00Z',
    }))
    await openSession()
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    await act(async () => { jest.advanceTimersByTime(10_000) })
    await act(async () => { jest.advanceTimersByTime(30_000) })
    await act(async () => { jest.advanceTimersByTime(10_000) })
    expect(await screen.findByText('総評')).toBeInTheDocument()
  })

  it('遅れて届いたレポートを、あとから返ったレポートなしの詳細で消さない', async () => {
    const s = session({ ended_at: new Date(NOW - 9 * 60_000).toISOString() })
    const report = {
      session_id: 1,
      summary_text: 'できた',
      scores_json: '{}',
      evidence_json: '{}',
      created_at: '2026-12-28T12:00:00Z',
      updated_at: '2026-12-28T12:00:00Z',
    }
    let releaseLate!: (detail: InterviewDetail) => void
    let releaseNewer!: (detail: InterviewDetail) => void
    mockList.mockResolvedValue({ sessions: [s], total: 1 })
    mockDetail.mockResolvedValueOnce(detailOf(s))
    mockDetail.mockImplementationOnce(() => new Promise((resolve) => { releaseLate = resolve }))
    mockDetail.mockImplementationOnce(() => new Promise((resolve) => { releaseNewer = resolve }))
    mockDetail.mockResolvedValue(detailOf(s))
    await openSession()
    expect(await screen.findByRole('status')).toHaveTextContent('レポートを生成中です...')
    await act(async () => { jest.advanceTimersByTime(10_000) })
    await act(async () => { jest.advanceTimersByTime(30_000) })
    await act(async () => { releaseLate(detailOf(s, report)) })
    expect(await screen.findByText('総評')).toBeInTheDocument()
    await act(async () => { releaseNewer(detailOf(s)) })
    expect(screen.getByText('総評')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'もう一度作る' })).not.toBeInTheDocument()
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

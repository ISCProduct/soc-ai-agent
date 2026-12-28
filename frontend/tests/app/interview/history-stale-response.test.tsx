/**
 * @jest-environment jsdom
 */
/**
 * 面接履歴で、後から届いた古い応答が現在の表示を上書きしないこと（SOCAIAGENT-797）。
 *
 * カードやページを素早く切り替えても、進行中の要求は止まらない。応答順は保証されないので、
 * 先に押した回の応答が後に届くと、最後に押した回と違う詳細・一覧が残る。
 *
 * 「古い応答が反映されていない」ことは waitFor では確かめられない。
 * 否定の判定が、応答の反映前に通ってしまう。settle / fail で act の中で解決してから判定する。
 */
import { act, fireEvent, render, screen } from '@testing-library/react'
import PageContent from '@/app/interview/history/page-content'
import { authService, type User } from '@/lib/auth'
import { interviewApi, type InterviewDetail, type InterviewSession } from '@/lib/interview'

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

type SessionList = Awaited<ReturnType<typeof interviewApi.listSessions>>

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

async function settle<T>(d: { promise: Promise<T>; resolve: (value: T) => void }, value: T) {
  await act(async () => {
    d.resolve(value)
    await d.promise
  })
}

async function fail<T>(d: { promise: Promise<T>; reject: (reason: unknown) => void }) {
  await act(async () => {
    d.reject(new Error('stale'))
    await d.promise.catch(() => undefined)
  })
}

const click = async (el: HTMLElement) => {
  await act(async () => { fireEvent.click(el) })
}

const session = (id: number): InterviewSession => ({
  id,
  user_id: 1,
  status: 'finished',
  language: 'ja',
  estimated_cost_usd: 0,
  template_version: 'v1',
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  company_name: `企業${id}`,
  position: 'エンジニア',
})

const detailOf = (id: number, text: string): InterviewDetail => ({
  session: session(id),
  utterances: [{ id, session_id: id, role: 'user', text, created_at: '2026-01-01T00:00:00Z' }],
  report: {
    session_id: id,
    summary_text: text,
    scores_json: '{}',
    evidence_json: '{}',
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
  },
})

describe('面接履歴の古い応答', () => {
  beforeEach(() => {
    jest.clearAllMocks()
    mockUser.mockReturnValue(user)
    mockTrend.mockResolvedValue([])
    mockPlayback.mockResolvedValue({ videos: [], cues: [], anchor: 'session_started_at' })
  })

  it('詳細: 古い応答が後から返っても最後に押した回が残る', async () => {
    mockList.mockResolvedValue({ sessions: [session(1), session(2)], total: 2 })
    const a = deferred<InterviewDetail>()
    const b = deferred<InterviewDetail>()
    mockDetail.mockReturnValueOnce(a.promise).mockReturnValueOnce(b.promise)

    render(<PageContent />)
    await click(await screen.findByText('企業1・エンジニアの練習'))
    await click(screen.getByText('企業2・エンジニアの練習'))

    await settle(b, detailOf(2, 'Bの回答'))
    expect(screen.getByText('Bの回答')).toBeInTheDocument()

    await settle(a, detailOf(1, 'Aの回答'))
    expect(screen.queryByText('Aの回答')).not.toBeInTheDocument()
    expect(screen.getByText('Bの回答')).toBeInTheDocument()
  })

  it('詳細: 古い応答が失敗しても最新の表示を壊さない', async () => {
    mockList.mockResolvedValue({ sessions: [session(1), session(2)], total: 2 })
    const a = deferred<InterviewDetail>()
    const b = deferred<InterviewDetail>()
    mockDetail.mockReturnValueOnce(a.promise).mockReturnValueOnce(b.promise)

    render(<PageContent />)
    await click(await screen.findByText('企業1・エンジニアの練習'))
    await click(screen.getByText('企業2・エンジニアの練習'))

    await settle(b, detailOf(2, 'Bの回答'))
    await fail(a)

    expect(screen.queryByText('面接詳細の取得に失敗しました')).not.toBeInTheDocument()
    expect(screen.getByText('Bの回答')).toBeInTheDocument()
  })

  it('詳細: 古い応答の完了で読み込み表示が消えない', async () => {
    mockList.mockResolvedValue({ sessions: [session(1), session(2)], total: 2 })
    const a = deferred<InterviewDetail>()
    const b = deferred<InterviewDetail>()
    mockDetail.mockReturnValueOnce(a.promise).mockReturnValueOnce(b.promise)

    render(<PageContent />)
    await screen.findByText('完了した面接がないためトレンドを表示できません。')
    await click(await screen.findByText('企業1・エンジニアの練習'))
    await click(screen.getByText('企業2・エンジニアの練習'))

    await settle(a, detailOf(1, 'Aの回答'))
    expect(screen.queryByText('Aの回答')).not.toBeInTheDocument()
    expect(screen.getByRole('status', { name: '面接の詳細を読み込み中' })).toBeInTheDocument()

    await settle(b, detailOf(2, 'Bの回答'))
    expect(screen.getByText('Bの回答')).toBeInTheDocument()
    expect(screen.queryByRole('status', { name: '面接の詳細を読み込み中' })).not.toBeInTheDocument()
  })

  it('一覧: 古いページの応答が後から返っても最後のページが残る', async () => {
    const page2 = deferred<SessionList>()
    const page3 = deferred<SessionList>()
    mockList.mockImplementation((_userId, page) => {
      if (page === 2) return page2.promise
      if (page === 3) return page3.promise
      return Promise.resolve({ sessions: [session(1)], total: 25 })
    })

    render(<PageContent />)
    await screen.findByText('企業1・エンジニアの練習')
    await click(screen.getByRole('button', { name: '次へ' }))
    await click(screen.getByRole('button', { name: '次へ' }))

    await settle(page3, { sessions: [session(3)], total: 25 })
    expect(screen.getByText('企業3・エンジニアの練習')).toBeInTheDocument()

    await settle(page2, { sessions: [session(2)], total: 25 })
    expect(screen.queryByText('企業2・エンジニアの練習')).not.toBeInTheDocument()
    expect(screen.getByText('企業3・エンジニアの練習')).toBeInTheDocument()
  })

  it('一覧: 古い応答の完了で読み込み表示が消えない', async () => {
    const page2 = deferred<SessionList>()
    const page3 = deferred<SessionList>()
    mockList.mockImplementation((_userId, page) => {
      if (page === 2) return page2.promise
      if (page === 3) return page3.promise
      return Promise.resolve({ sessions: [session(1)], total: 25 })
    })

    render(<PageContent />)
    await screen.findByText('企業1・エンジニアの練習')
    await click(screen.getByRole('button', { name: '次へ' }))
    await click(screen.getByRole('button', { name: '次へ' }))

    await settle(page2, { sessions: [session(2)], total: 25 })
    expect(screen.queryByText('企業2・エンジニアの練習')).not.toBeInTheDocument()
    expect(screen.getByRole('status', { name: '面接履歴を読み込み中' })).toBeInTheDocument()

    await settle(page3, { sessions: [session(3)], total: 25 })
    expect(screen.getByText('企業3・エンジニアの練習')).toBeInTheDocument()
    expect(screen.queryByRole('status', { name: '面接履歴を読み込み中' })).not.toBeInTheDocument()
  })

  it('一覧: 古い応答が失敗しても最新の一覧を空にしない', async () => {
    const page2 = deferred<SessionList>()
    const page3 = deferred<SessionList>()
    mockList.mockImplementation((_userId, page) => {
      if (page === 2) return page2.promise
      if (page === 3) return page3.promise
      return Promise.resolve({ sessions: [session(1)], total: 25 })
    })

    render(<PageContent />)
    await screen.findByText('企業1・エンジニアの練習')
    await click(screen.getByRole('button', { name: '次へ' }))
    await click(screen.getByRole('button', { name: '次へ' }))

    await settle(page3, { sessions: [session(3)], total: 25 })
    await fail(page2)

    expect(screen.queryByText('面接履歴の取得に失敗しました')).not.toBeInTheDocument()
    expect(screen.getByText('企業3・エンジニアの練習')).toBeInTheDocument()
  })
})

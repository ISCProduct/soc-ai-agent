/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/interview/page-content'
import { INTERVIEW_LOBBY_DRAFT_KEY } from '@/app/interview/lobbyDraft'

// SOCAIAGENT-853: 面接ページでの段階・企業の募集職種の配線。
// 予定からの初期選択は「その企業の予定を取り終えた時点で1回だけ」で、学生が手で選んだ段階は上書きしない。

// 依存配列に入るので、毎回同じオブジェクトを返す
let mockSearchParams = new URLSearchParams()
const mockRouter = { push: jest.fn(), replace: jest.fn(), back: jest.fn() }
const mockUser = { user_id: 1, name: 'テスト' }
const mockMedia = {}
jest.mock('next/navigation', () => ({
  useRouter: () => mockRouter,
  useSearchParams: () => mockSearchParams,
}))
jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => mockUser,
    getUserFetchHeaders: () => ({}),
  },
}))
jest.mock('@/lib/interview/live2d-loader', () => ({ preloadLive2D: jest.fn() }))
jest.mock('@/app/interview/hooks/useInterviewMedia', () => ({ useInterviewMedia: () => mockMedia }))

/** useInterviewSession に渡った段階（面接の質問生成へ送る値）を記録する */
const sessionStages: string[] = []
jest.mock('@/app/interview/hooks/useInterviewSession', () => ({
  useInterviewSession: (args: { interviewStage?: string }) => {
    sessionStages.push(args.interviewStage ?? '')
    return { totalQuestionCount: 3, questionElapsedSeconds: 0, partialAi: '' }
  },
}))
jest.mock('@/app/interview/components/LobbyScreen', () => ({
  __esModule: true,
  default: () => <div data-testid="lobby" />,
}))

const future = '2099-01-01T10:00:00+09:00'
const companies = [{ id: 1, name: 'A社' }, { id: 2, name: 'B社' }, { id: 3, name: 'C社' }, { id: 4, name: 'D社' }]
const scheduleEvents = [
  { company_name: 'A社', stage: '2次面接', scheduled_at: future },
  { company_name: 'B社', stage: '最終面接', scheduled_at: future },
]

const ok = (body: unknown) => Promise.resolve({ ok: true, status: 200, json: async () => body } as Response)

let releaseSchedule: (() => void) | null = null
let scheduleCalls = 0

function mockFetch({ holdSchedule = false } = {}) {
  global.fetch = jest.fn((input: RequestInfo | URL) => {
    const url = String(input)
    if (url.startsWith('/api/schedule')) {
      scheduleCalls++
      if (!holdSchedule) return ok(scheduleEvents)
      return new Promise<Response>((resolve) => {
        releaseSchedule = () => resolve({ ok: true, status: 200, json: async () => scheduleEvents } as Response)
      })
    }
    if (url.includes('/job-positions')) {
      return ok(url.includes('/companies/1/') ? { positions: [{ id: 11, title: 'A社の組込みエンジニア' }] } : { positions: [] })
    }
    if (url.startsWith('/api/companies?')) return ok({ companies })
    return ok({ style_tags: [], top_questions: [] })
  }) as unknown as typeof fetch
}

const stageGroup = () => screen.getByRole('radiogroup', { name: '面接の段階' })
const stageRadio = (label: string) => within(stageGroup()).getByRole('radio', { name: label })

async function selectCompany(name: string) {
  fireEvent.click(await screen.findByRole('button', { name }))
}

describe('面接ページ: 段階と募集職種の配線', () => {
  const originalFetch = global.fetch
  beforeEach(() => {
    mockSearchParams = new URLSearchParams()
    sessionStages.length = 0
    releaseSchedule = null
    scheduleCalls = 0
    window.sessionStorage.clear()
  })
  afterEach(() => { global.fetch = originalFetch })

  it('予定にある次の面接の段階を初めから選び、面接に渡す', async () => {
    mockFetch()
    render(<PageContent />)
    await selectCompany('A社')
    await waitFor(() => expect(stageRadio('二次面接')).toBeChecked())
    expect(sessionStages.at(-1)).toBe('second')
  })

  it('手で選んだ段階は、遅れて届いた予定で上書きしない', async () => {
    mockFetch({ holdSchedule: true })
    render(<PageContent />)
    await selectCompany('A社')
    fireEvent.click(stageRadio('一次面接'))
    await act(async () => { releaseSchedule?.() })
    await act(async () => { await new Promise((r) => setTimeout(r, 0)) })
    expect(stageRadio('一次面接')).toBeChecked()
    expect(sessionStages.at(-1)).toBe('first')
  })

  it('企業を切り替えたら段階と募集職種の選択を外し、予定の無い企業では指定なしに戻す', async () => {
    mockFetch()
    render(<PageContent />)
    await selectCompany('A社')
    await waitFor(() => expect(stageRadio('二次面接')).toBeChecked())
    fireEvent.click(await screen.findByRole('radio', { name: 'A社の組込みエンジニア' }))
    expect(screen.getByRole('radio', { name: 'A社の組込みエンジニア' })).toBeChecked()

    await selectCompany('C社')
    await waitFor(() => expect(stageRadio('指定しない')).toBeChecked())
    expect(screen.queryByRole('radio', { name: 'A社の組込みエンジニア' })).not.toBeInTheDocument()
    // 職種は固定の一覧の先頭に戻る（job-* のまま残さない）
    const positions = screen.getByRole('radiogroup', { name: '応募職種' })
    expect(within(positions).getAllByRole('radio')[0]).toHaveAttribute('aria-checked', 'true')
  })

  it('予定の無い企業どうしで切り替えたら、前の企業で選んだ段階を残さない', async () => {
    mockFetch()
    render(<PageContent />)
    await selectCompany('C社')
    fireEvent.click(stageRadio('一次面接'))
    await selectCompany('D社')
    await waitFor(() => expect(stageRadio('指定しない')).toBeChecked())
  })

  it('手で選んだあとでも、別の企業に切り替えたらその企業の予定で選び直す', async () => {
    mockFetch()
    render(<PageContent />)
    await selectCompany('A社')
    await waitFor(() => expect(stageRadio('二次面接')).toBeChecked())
    fireEvent.click(stageRadio('一次面接'))
    await selectCompany('B社')
    await waitFor(() => expect(stageRadio('最終面接')).toBeChecked())
  })

  it('予定の一覧は最初に1回だけ取りに行く（企業を変えるたびに取り直さない）', async () => {
    mockFetch()
    render(<PageContent />)
    await selectCompany('A社')
    await waitFor(() => expect(stageRadio('二次面接')).toBeChecked())
    await selectCompany('B社')
    await waitFor(() => expect(stageRadio('最終面接')).toBeChecked())
    expect(scheduleCalls).toBe(1)
  })

  it('ロビーを下書きから復元したときは、予定の段階で上書きしない', async () => {
    mockFetch()
    window.sessionStorage.setItem(INTERVIEW_LOBBY_DRAFT_KEY, JSON.stringify({
      company: { id: 1, name: 'A社' }, positionId: 'engineer', positionCategory: 'general', stage: 'first',
    }))
    render(<PageContent />)
    await screen.findByTestId('lobby')
    await act(async () => { await new Promise((r) => setTimeout(r, 20)) })
    expect(sessionStages.at(-1)).toBe('first')
  })
})

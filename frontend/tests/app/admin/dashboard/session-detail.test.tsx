/**
 * @jest-environment jsdom
 */
// SOCAIAGENT-789: 面接詳細の取得失敗を空表示にせず、古い応答で上書きしない
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/dashboard/page-content'
import { GATEWAY_USER_MESSAGE } from '@/lib/user-facing-error'

jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace: jest.fn() }),
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
  },
}))
jest.mock('@/lib/entitlements', () => ({
  ...jest.requireActual('@/lib/entitlements'),
  fetchEntitlements: async () => ({ plan: 'pro', features: { export: true } }),
}))
jest.mock('@/components/admin/SchoolFilterSelect', () => ({ SchoolFilterSelect: () => null }))
jest.mock('@/components/admin/ConversionFunnelCard', () => ({ ConversionFunnelCard: () => null }))
jest.mock('@/components/interview/InterviewTrendChart', () => ({
  __esModule: true,
  default: () => null,
}))

const EMPTY_TITLE = 'この学生はまだAI面接を受けていません'
const FETCH_FAILED = '面接履歴の取得に失敗しました'
const NETWORK_ERROR = '通信エラーが発生しました。しばらくしてから再試行してください。'
const LOADING_LABEL = 'セッション履歴を読み込み中'

type Summary = {
  user_id: number
  name: string
  email: string
  role: string
  registered_at: string
  session_count: number
  last_session_at: string | null
  avg_score: number | null
}

type MockResponse = {
  ok: boolean
  status: number
  text: () => Promise<string>
  json: () => Promise<unknown>
}

const USER_A: Summary = {
  user_id: 1,
  name: '学生A',
  email: 'a@example.com',
  role: 'student',
  registered_at: '2026-09-01T00:00:00Z',
  session_count: 2,
  last_session_at: null,
  avg_score: null,
}

const USER_B: Summary = {
  user_id: 2,
  name: '学生B',
  email: 'b@example.com',
  role: 'student',
  registered_at: '2026-09-02T00:00:00Z',
  session_count: 1,
  last_session_at: null,
  avg_score: null,
}

function session(sessionId: number, avg: number) {
  return {
    session_id: sessionId,
    ended_at: '2026-10-01T00:00:00Z',
    avg_score: avg,
    scores: {},
  }
}

function jsonResponse(status: number, body: unknown): MockResponse {
  const raw = typeof body === 'string' ? body : JSON.stringify(body)
  return {
    ok: status < 400,
    status,
    text: async () => raw,
    json: async () => {
      if (typeof body === 'string') throw new SyntaxError('Unexpected token')
      return body
    },
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((res) => {
    resolve = res
  })
  return { promise, resolve }
}

const originalFetch = global.fetch
let sessionsImpl: (userId: string) => Promise<MockResponse> = async () =>
  jsonResponse(200, { sessions: [] })

function installFetch(users: Summary[] = [USER_A, USER_B]) {
  const fetchMock = jest.fn(async (input: RequestInfo | URL): Promise<MockResponse> => {
    const url = String(input)
    if (url.startsWith('/api/admin/dashboard/users?')) {
      return jsonResponse(200, { users, total: users.length })
    }
    const match = url.match(/\/api\/admin\/dashboard\/users\/(\d+)\/sessions/)
    if (match) return sessionsImpl(match[1])
    if (url.startsWith('/api/admin/interview-hint-gaps')) {
      return jsonResponse(200, { gaps: [] })
    }
    return jsonResponse(200, {})
  })
  global.fetch = fetchMock as unknown as typeof fetch
  return fetchMock
}

function sessionGets(fetchMock: jest.Mock): string[] {
  return fetchMock.mock.calls
    .map((call) => String(call[0]))
    .filter((url) => /\/users\/\d+\/sessions$/.test(url))
}

async function openDetail(name: string) {
  const row = screen.getByText(name).closest('tr')
  if (!row) throw new Error(`${name} の行が見つかりません`)
  fireEvent.click(within(row).getByRole('button', { name: '利用者の詳細を開く' }))
}

async function renderDashboard() {
  render(<PageContent />)
  await screen.findByText('学生A')
}

describe('管理ダッシュボード 面接詳細', () => {
  beforeEach(() => {
    sessionsImpl = async () => jsonResponse(200, { sessions: [] })
  })

  afterEach(() => {
    global.fetch = originalFetch
  })

  it('500 のとき「受けていません」ではなくエラーと再試行を出す', async () => {
    sessionsImpl = async () => jsonResponse(500, 'boom')
    installFetch()
    await renderDashboard()
    await openDetail('学生A')

    expect(await screen.findByText(FETCH_FAILED)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '再試行' })).toBeInTheDocument()
    expect(screen.queryByText(EMPTY_TITLE)).not.toBeInTheDocument()
  })

  it('503 はゲートウェイ向けの文言を出し、空表示にしない', async () => {
    sessionsImpl = async () => jsonResponse(503, { error: 'x' })
    installFetch()
    await renderDashboard()
    await openDetail('学生A')

    expect(await screen.findByText(GATEWAY_USER_MESSAGE)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '再試行' })).toBeInTheDocument()
    expect(screen.queryByText(EMPTY_TITLE)).not.toBeInTheDocument()
  })

  it('404 のとき Backend の文言を出す', async () => {
    sessionsImpl = async () => jsonResponse(404, { error: 'user not found' })
    installFetch()
    await renderDashboard()
    await openDetail('学生A')

    expect(await screen.findByText('user not found')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '再試行' })).toBeInTheDocument()
    expect(screen.queryByText(EMPTY_TITLE)).not.toBeInTheDocument()
  })

  it('403 のときも空表示ではなくエラーを出す', async () => {
    sessionsImpl = async () => jsonResponse(403, { error: 'forbidden' })
    installFetch()
    await renderDashboard()
    await openDetail('学生A')

    expect(await screen.findByText('forbidden')).toBeInTheDocument()
    expect(screen.queryByText(EMPTY_TITLE)).not.toBeInTheDocument()
  })

  it('HTML のエラーページは空表示ではなくゲートウェイ向けの文言を出す', async () => {
    sessionsImpl = async () => jsonResponse(500, '<html><body>bad gateway</body></html>')
    installFetch()
    await renderDashboard()
    await openDetail('学生A')

    expect(await screen.findByText(GATEWAY_USER_MESSAGE)).toBeInTheDocument()
    expect(screen.queryByText(EMPTY_TITLE)).not.toBeInTheDocument()
  })

  it('通信断のときもエラーと再試行を出す', async () => {
    sessionsImpl = async () => {
      throw new TypeError('Failed to fetch')
    }
    installFetch()
    await renderDashboard()
    await openDetail('学生A')

    expect(await screen.findByText(NETWORK_ERROR)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '再試行' })).toBeInTheDocument()
    expect(screen.queryByText(EMPTY_TITLE)).not.toBeInTheDocument()
  })

  it('成功して 0 件なら従来の空表示を出す', async () => {
    sessionsImpl = async () => jsonResponse(200, { sessions: [] })
    installFetch()
    await renderDashboard()
    await openDetail('学生A')

    expect(await screen.findByText(EMPTY_TITLE)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '再試行' })).not.toBeInTheDocument()
    expect(screen.queryByText(FETCH_FAILED)).not.toBeInTheDocument()
  })

  it('成功すれば履歴の表を出す', async () => {
    sessionsImpl = async () => jsonResponse(200, { sessions: [session(11, 4)] })
    installFetch()
    await renderDashboard()
    await openDetail('学生A')

    expect(await screen.findByText('4.0')).toBeInTheDocument()
    expect(screen.queryByText(EMPTY_TITLE)).not.toBeInTheDocument()
  })

  it('再試行で同じ学生を再取得する', async () => {
    const responses = [
      jsonResponse(500, 'boom'),
      jsonResponse(200, { sessions: [session(11, 4)] }),
    ]
    let index = 0
    sessionsImpl = async () => {
      const next = responses[index]
      index += 1
      if (!next) throw new Error('想定外の再取得')
      return next
    }
    const fetchMock = installFetch()
    await renderDashboard()
    await openDetail('学生A')

    expect(await screen.findByText(FETCH_FAILED)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '再試行' }))

    expect(await screen.findByText('4.0')).toBeInTheDocument()
    expect(screen.queryByText(FETCH_FAILED)).not.toBeInTheDocument()
    expect(sessionGets(fetchMock).filter((url) => url.endsWith('/users/1/sessions'))).toHaveLength(2)
  })

  it('取得中は読み込み表示を出す', async () => {
    const pending = deferred<MockResponse>()
    sessionsImpl = () => pending.promise
    installFetch()
    await renderDashboard()
    await openDetail('学生A')

    expect(await screen.findByRole('status', { name: LOADING_LABEL })).toBeInTheDocument()
    expect(screen.queryByText(EMPTY_TITLE)).not.toBeInTheDocument()
    await act(async () => {
      pending.resolve(jsonResponse(200, { sessions: [] }))
    })
  })

  it('別の学生を開いても古い応答で上書きしない', async () => {
    const studentA = deferred<MockResponse>()
    const studentB = deferred<MockResponse>()
    sessionsImpl = (userId) => (userId === '1' ? studentA.promise : studentB.promise)
    installFetch()
    await renderDashboard()

    await openDetail('学生A')
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape', code: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    await openDetail('学生B')
    await act(async () => {
      studentB.resolve(jsonResponse(200, { sessions: [session(21, 3)] }))
    })
    expect(await screen.findByText('3.0')).toBeInTheDocument()

    await act(async () => {
      studentA.resolve(jsonResponse(200, { sessions: [session(11, 5)] }))
    })
    expect(screen.queryByText('5.0')).not.toBeInTheDocument()
    expect(screen.getByText('3.0')).toBeInTheDocument()
    expect(screen.getByRole('dialog')).toHaveTextContent('学生B')
  })

  it('先に終わった学生の応答では、後から開いた学生の読み込みを終わらせない', async () => {
    const studentA = deferred<MockResponse>()
    const studentB = deferred<MockResponse>()
    sessionsImpl = (userId) => (userId === '1' ? studentA.promise : studentB.promise)
    installFetch()
    await renderDashboard()

    await openDetail('学生A')
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape', code: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    await openDetail('学生B')
    expect(await screen.findByRole('status', { name: LOADING_LABEL })).toBeInTheDocument()
    await act(async () => {
      studentA.resolve(jsonResponse(200, { sessions: [session(11, 5)] }))
    })
    expect(screen.getByRole('status', { name: LOADING_LABEL })).toBeInTheDocument()
    expect(screen.queryByText('5.0')).not.toBeInTheDocument()
    expect(screen.queryByText(EMPTY_TITLE)).not.toBeInTheDocument()
  })

  it('学生Aの失敗が遅れても、学生Bの成功表示をエラーにしない', async () => {
    const studentA = deferred<MockResponse>()
    const studentB = deferred<MockResponse>()
    sessionsImpl = (userId) => (userId === '1' ? studentA.promise : studentB.promise)
    installFetch()
    await renderDashboard()

    await openDetail('学生A')
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape', code: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    await openDetail('学生B')
    await act(async () => {
      studentB.resolve(jsonResponse(200, { sessions: [session(21, 3)] }))
    })
    expect(await screen.findByText('3.0')).toBeInTheDocument()

    await act(async () => {
      studentA.resolve(jsonResponse(500, 'boom'))
    })
    expect(screen.queryByText(FETCH_FAILED)).not.toBeInTheDocument()
    expect(screen.getByText('3.0')).toBeInTheDocument()
    expect(screen.getByRole('dialog')).toHaveTextContent('学生B')
  })

  it('sessions が配列でない応答は未受験にしない', async () => {
    sessionsImpl = () => Promise.resolve(jsonResponse(200, { sessions: 'nope' }))
    installFetch()
    await renderDashboard()

    await openDetail('学生A')
    expect(await screen.findByText(FETCH_FAILED)).toBeInTheDocument()
    expect(screen.queryByText(EMPTY_TITLE)).not.toBeInTheDocument()
  })
})

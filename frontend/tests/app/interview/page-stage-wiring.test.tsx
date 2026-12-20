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
const mockMedia = { stopStream: jest.fn() }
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
  default: ({ onBack }: { onBack: () => void }) => (
    <div data-testid="lobby"><button type="button" onClick={onBack}>選択に戻る</button></div>
  ),
}))

const future = '2099-01-01T10:00:00+09:00'
const companies = [{ id: 1, name: 'A社' }, { id: 2, name: 'B社' }, { id: 3, name: 'C社' }, { id: 4, name: 'D社' }]
const scheduleEvents = [
  { company_name: 'A社', stage: '2次面接', scheduled_at: future },
  { company_name: 'B社', stage: '最終面接', scheduled_at: future },
]

const ok = (body: unknown) => Promise.resolve({ ok: true, status: 200, json: async () => body } as Response)

let releaseSchedule: (() => void) | null = null
let releaseResolve: (() => void) | null = null
let scheduleCalls = 0

/**
 * holdResolve: 入力した企業名の解決（/api/companies?limit=20&name=...）を止め、releaseResolve で A社(id:1) を返す。
 * 一覧には A社 を出さず（名前つきの一覧は空）、入力直後は id:0 の仮選択のままにする。
 */
function mockFetch({
  holdSchedule = false,
  holdResolve = false,
  hintsResponse = (_init?: RequestInit) => ok({ style_tags: [], top_questions: [] }),
}: { holdSchedule?: boolean, holdResolve?: boolean, hintsResponse?: (init?: RequestInit) => Promise<Response> } = {}) {
  global.fetch = jest.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (holdResolve && url.startsWith('/api/companies?')) {
      if (!url.includes('name=')) return ok({ companies: companies.filter((c) => c.name !== 'A社') })
      if (!url.includes('limit=20')) return ok({ companies: [] })
      return new Promise<Response>((resolve) => {
        releaseResolve = () => resolve({ ok: true, status: 200, json: async () => ({ companies: [companies[0]] }) } as Response)
      })
    }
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
    if (url.startsWith('/api/companies/web-search')) return ok({ results: [{ name: 'Web合成社', description: '合成の説明' }] })
    if (url === '/api/companies/interview-hints') return hintsResponse(init)
    return ok({})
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
    releaseResolve = null
    scheduleCalls = 0
    window.sessionStorage.clear()
  })
  afterEach(() => { global.fetch = originalFetch })

  it('AIの利用上限に達したら再開時期を案内し、面接開始はできるが再読み込みは出さない', async () => {
    const message = 'AIの利用上限に達しました。上限は日本時間の0時（月の上限は毎月1日の0時）に戻ります。'
    const hintsResponse = jest.fn(async () => ({
      ok: false, status: 429, json: async () => ({ code: 'ai_budget_exceeded', error: message }),
    } as Response))
    mockFetch({ hintsResponse })
    render(<PageContent />)
    await selectCompany('A社')

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent(message)
    expect(within(alert).queryByRole('button')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: '面接を開始する' })).toBeEnabled()
    expect(hintsResponse).toHaveBeenCalledTimes(1)
  })

  it('面接傾向の一時的な取得失敗は、同じ条件で再読み込みできる', async () => {
    const hintsResponse = jest.fn()
      .mockResolvedValueOnce({ ok: false, status: 502, json: async () => ({ error: '内部メッセージ' }) })
      .mockImplementationOnce(() => ok({ style_tags: ['技術重視'], top_questions: [] }))
    mockFetch({ hintsResponse })
    render(<PageContent />)
    await selectCompany('A社')

    const alert = await screen.findByRole('alert')
    expect(alert).not.toHaveTextContent('内部メッセージ')
    fireEvent.click(within(alert).getByRole('button', { name: '再読み込み' }))
    expect(await screen.findByText('技術重視')).toBeInTheDocument()
    const fetchCalls = jest.mocked(global.fetch).mock.calls.filter(([url]) => url === '/api/companies/interview-hints')
    expect(fetchCalls).toHaveLength(2)
    expect(fetchCalls[1][1]?.body).toBe(fetchCalls[0][1]?.body)
  })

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

  /** 企業名を入力して id:0 の仮選択にし、登録企業の解決（id の付与）を止めたままにする */
  async function typeUnresolvedCompany(name: string) {
    await screen.findByRole('button', { name: 'B社' })
    fireEvent.change(screen.getByRole('textbox', { name: '企業名' }), { target: { value: name } })
    // デバウンス後に解決の要求が出るまで待つ
    await waitFor(() => expect(releaseResolve).not.toBeNull(), { timeout: 2000 })
  }

  it('同じ企業名のまま id だけ後から付いても、手で選んだ段階を消さない', async () => {
    mockFetch({ holdResolve: true })
    render(<PageContent />)
    await typeUnresolvedCompany('A社')
    await waitFor(() => expect(stageRadio('二次面接')).toBeChecked())
    fireEvent.click(stageRadio('最終面接'))
    await act(async () => { releaseResolve?.() })
    await act(async () => { await new Promise((r) => setTimeout(r, 0)) })
    // id が付いた（A社の募集職種が出る）あとも、選んだ段階のまま
    await screen.findByRole('radio', { name: 'A社の組込みエンジニア' })
    expect(stageRadio('最終面接')).toBeChecked()
    expect(sessionStages.at(-1)).toBe('final')
  })

  it('同じ企業名のまま id だけ後から付いても、予定から入れた段階を消さない', async () => {
    mockFetch({ holdResolve: true })
    render(<PageContent />)
    await typeUnresolvedCompany('A社')
    await waitFor(() => expect(stageRadio('二次面接')).toBeChecked())
    await act(async () => { releaseResolve?.() })
    await screen.findByRole('radio', { name: 'A社の組込みエンジニア' })
    expect(stageRadio('二次面接')).toBeChecked()
  })

  it('id が付いたあとに別の企業へ切り替えたら、従来どおり段階を戻し、その企業の予定を入れる', async () => {
    mockFetch({ holdResolve: true })
    render(<PageContent />)
    await typeUnresolvedCompany('A社')
    fireEvent.click(stageRadio('最終面接'))
    await act(async () => { releaseResolve?.() })
    await screen.findByRole('radio', { name: 'A社の組込みエンジニア' })
    // 入力を消して一覧に戻し、別の企業を選ぶ
    fireEvent.change(screen.getByRole('textbox', { name: '企業名' }), { target: { value: '' } })
    await selectCompany('C社')
    await waitFor(() => expect(stageRadio('指定しない')).toBeChecked())
    await selectCompany('B社')
    await waitFor(() => expect(stageRadio('最終面接')).toBeChecked())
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

  // CodeRabbit 4903475489: 段階を選ぶ前にロビーへ進み、その間に予定が届いても、選択画面へ戻ったら予定の段階を入れる
  it('ロビーにいる間に予定が届いたら、選択画面へ戻ったときにその段階を選ぶ', async () => {
    mockFetch({ holdSchedule: true })
    render(<PageContent />)
    await selectCompany('A社')
    fireEvent.click(screen.getByRole('button', { name: '面接を開始する' }))
    await screen.findByTestId('lobby')
    await act(async () => { releaseSchedule?.() })
    await act(async () => { await new Promise((r) => setTimeout(r, 0)) })
    fireEvent.click(screen.getByRole('button', { name: '選択に戻る' }))
    await waitFor(() => expect(stageRadio('二次面接')).toBeChecked())
  })

  it('下書きから復元したロビーから選択画面へ戻っても、復元した段階を予定で上書きしない', async () => {
    mockFetch()
    window.sessionStorage.setItem(INTERVIEW_LOBBY_DRAFT_KEY, JSON.stringify({
      company: { id: 1, name: 'A社' }, positionId: 'engineer', positionCategory: 'general', stage: 'first',
    }))
    render(<PageContent />)
    await screen.findByTestId('lobby')
    await act(async () => { await new Promise((r) => setTimeout(r, 20)) })
    fireEvent.click(screen.getByRole('button', { name: '選択に戻る' }))
    await act(async () => { await new Promise((r) => setTimeout(r, 20)) })
    expect(stageRadio('一次面接')).toBeChecked()
  })
  // CodeRabbit: 逆方向（登録 ID → 仮 ID 0）でも、同じ企業名なら選んだ段階を消さない
  it('同じ企業名のまま登録 ID から仮 ID 0 に戻っても、手で選んだ段階を消さない', async () => {
    mockFetch({ holdResolve: true })
    render(<PageContent />)
    await typeUnresolvedCompany('A社')
    await act(async () => { releaseResolve?.() })
    await screen.findByRole('radio', { name: 'A社の組込みエンジニア' })
    fireEvent.click(stageRadio('最終面接'))
    // 同じ名前を入力し直すと、解決されるまで id:0 の仮選択になる
    fireEvent.change(screen.getByRole('textbox', { name: '企業名' }), { target: { value: 'A社 ' } })
    await act(async () => { await new Promise((r) => setTimeout(r, 0)) })
    expect(stageRadio('最終面接')).toBeChecked()
    expect(sessionStages.at(-1)).toBe('final')
  })

  // CodeRabbit: 企業固有の職種を外すときは、今の分類（SIer）の先頭に戻す（一般職種の先頭にしない）
  it('SIer 分類で企業固有の職種を選んだまま企業を切り替えたら、SIer の先頭の職種に戻す', async () => {
    mockFetch()
    render(<PageContent />)
    await selectCompany('A社')
    fireEvent.click(screen.getByRole('button', { name: /SIer職種/ }))
    fireEvent.click(await screen.findByRole('radio', { name: 'A社の組込みエンジニア' }))
    await selectCompany('C社')
    await waitFor(() => expect(screen.queryByRole('radio', { name: 'A社の組込みエンジニア' })).not.toBeInTheDocument())
    const positions = screen.getByRole('radiogroup', { name: '応募職種' })
    expect(within(positions).getAllByRole('radio')[0]).toHaveAttribute('aria-checked', 'true')
  })
})

// SOCAIAGENT-1030: 面接傾向のヒントは企業が確定したときだけ読み、前の呼び出しは中断する
describe('面接ページ: 面接傾向ヒントの読み込み', () => {
  const originalFetch = global.fetch
  beforeEach(() => {
    mockSearchParams = new URLSearchParams()
    releaseSchedule = null
    releaseResolve = null
    window.sessionStorage.clear()
    // 0.6 秒の待ちを実時間で待たない
    jest.useFakeTimers()
  })
  afterEach(() => {
    jest.useRealTimers()
    global.fetch = originalFetch
  })

  const hintsCalls = () => jest.mocked(global.fetch).mock.calls.filter(([url]) => url === '/api/companies/interview-hints')
  /** ヒントの 0.6 秒の待ちを十分に過ぎるまで待つ */
  const waitPastHintsDebounce = () => act(async () => { await jest.advanceTimersByTimeAsync(900) })

  it('企業名を入力している間は呼ばず、登録企業に解決したら1回だけ呼ぶ', async () => {
    mockFetch({ holdResolve: true })
    render(<PageContent />)
    await screen.findByRole('button', { name: 'B社' })
    const input = screen.getByRole('textbox', { name: '企業名' })
    fireEvent.change(input, { target: { value: 'A' } })
    fireEvent.change(input, { target: { value: 'A社' } })
    await waitFor(() => expect(releaseResolve).not.toBeNull(), { timeout: 2000 })
    await waitPastHintsDebounce()
    expect(hintsCalls()).toHaveLength(0)

    expect(screen.queryByText(/面接傾向はまだありません/)).not.toBeInTheDocument()

    await act(async () => { releaseResolve?.() })
    await waitFor(() => expect(hintsCalls()).toHaveLength(1), { timeout: 2000 })
    expect(JSON.parse(String(hintsCalls()[0][1]?.body))).toMatchObject({ company_name: 'A社' })
    // 確定したら中立の文言は消え、読んだ結果（ここでは空）を出す
    expect(await screen.findByText(/面接傾向はまだありません/)).toBeInTheDocument()
    expect(screen.queryByText('企業名が確定すると、面接傾向を表示します。')).not.toBeInTheDocument()
  })

  it('未登録の企業名は選択画面では呼ばず、ロビーへ進んだら呼ぶ', async () => {
    mockFetch()
    render(<PageContent />)
    await screen.findByRole('button', { name: 'B社' })
    fireEvent.change(screen.getByRole('textbox', { name: '企業名' }), { target: { value: '未登録テスト社' } })
    await waitPastHintsDebounce()
    await waitPastHintsDebounce()
    expect(hintsCalls()).toHaveLength(0)
    // 読みに行っていないので「まだありません」とは出さない
    expect(screen.getByText('企業名が確定すると、面接傾向を表示します。')).toBeInTheDocument()
    expect(screen.queryByText(/面接傾向はまだありません/)).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '面接を開始する' }))
    await screen.findByTestId('lobby')
    await waitFor(() => expect(hintsCalls()).toHaveLength(1), { timeout: 2000 })
    expect(JSON.parse(String(hintsCalls()[0][1]?.body))).toMatchObject({ company_name: '未登録テスト社' })
  })

  it('Web 検索の結果を選んだら、仮選択にせずすぐ呼ぶ', async () => {
    mockFetch()
    render(<PageContent />)
    fireEvent.click(await screen.findByRole('button', { name: /Webから探す/ }))
    fireEvent.change(screen.getByRole('textbox', { name: '企業名' }), { target: { value: 'Web合成社' } })
    fireEvent.click(await screen.findByRole('option', { name: /Web合成社/ }))
    await waitPastHintsDebounce()
    expect(hintsCalls()).toHaveLength(1)
    expect(JSON.parse(String(hintsCalls()[0][1]?.body))).toMatchObject({ company_name: 'Web合成社' })
    expect(screen.queryByText('企業名が確定すると、面接傾向を表示します。')).not.toBeInTheDocument()
  })

  it('未登録の企業名でロビーへ進んでから選択画面へ戻っても、読んだヒントを消さない', async () => {
    mockFetch({ hintsResponse: () => ok({ style_tags: ['未登録の傾向'], top_questions: [] }) })
    render(<PageContent />)
    await screen.findByRole('button', { name: 'B社' })
    fireEvent.change(screen.getByRole('textbox', { name: '企業名' }), { target: { value: '未登録テスト社' } })
    fireEvent.click(screen.getByRole('button', { name: '面接を開始する' }))
    await screen.findByTestId('lobby')
    await waitFor(() => expect(hintsCalls()).toHaveLength(1), { timeout: 2000 })
    await waitPastHintsDebounce()

    fireEvent.click(screen.getByRole('button', { name: '選択に戻る' }))
    expect(await screen.findByText('未登録の傾向')).toBeInTheDocument()
    await waitPastHintsDebounce()
    expect(hintsCalls()).toHaveLength(1)
  })

  it('企業を切り替えたら前の呼び出しを中断し、中断ではエラーを出さない', async () => {
    let calls = 0
    const hintsResponse = (init?: RequestInit) => {
      calls++
      if (calls > 1) return ok({ style_tags: ['C社の傾向'], top_questions: [] })
      // 1回目は返さずに待ち、中断されたら fetch と同じく AbortError で失敗する
      return new Promise<Response>((_resolve, reject) => {
        init?.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))
      })
    }
    mockFetch({ hintsResponse })
    render(<PageContent />)
    await selectCompany('A社')
    await waitFor(() => expect(hintsCalls()).toHaveLength(1), { timeout: 2000 })
    const firstSignal = hintsCalls()[0][1]?.signal

    await selectCompany('C社')
    expect(firstSignal?.aborted).toBe(true)
    expect(await screen.findByText('C社の傾向', {}, { timeout: 2000 })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})

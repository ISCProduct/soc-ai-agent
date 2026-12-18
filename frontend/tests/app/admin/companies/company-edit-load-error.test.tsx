/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import PageContent from '@/app/admin/companies/[id]/edit/page-content'

// SOCAIAGENT-928: 技術情報の編集画面で、403/500 の応答を企業データとして読み込まない。
// 以前は応答の {error} を企業データとして入れ、入力欄が空になったまま保存で上書きできた。
// 取得後の読み直しが失敗した場合も、理由を出して保存を押せないようにする。
// 初回の読み込みが終わる前・失敗したときも保存させない（空の技術情報で上書きするため）。

let mockId = '7'
jest.mock('next/navigation', () => ({ useRouter: () => ({ replace: jest.fn() }), useParams: () => ({ id: mockId }) }))
jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
    getAdminFetchHeaders: () => ({ 'X-Admin': '1' }),
  },
}))
jest.mock('@/lib/admin/school-access', () => ({
  getAdminSchoolAccess: () => Promise.resolve({ restricted: false }),
}))
jest.mock('@/components/admin/CompanyAspectTabs', () => ({ CompanyAspectTabs: () => null }))

const COMPANY = { name: 'サンプル株式会社', industry: 'IT・ソフトウェア', tech_stack: '["Go"]' }

const originalFetch = global.fetch

function reply(status: number, body: unknown) {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
    text: async () => JSON.stringify(body),
  }
}

describe('企業の技術情報の編集画面（読み込み失敗）', () => {
  afterEach(() => {
    global.fetch = originalFetch
    mockId = '7'
  })

  it.each([
    [403, { error: 'forbidden' }, 'この企業情報を見る権限がありません。'],
    [500, { error: 'internal server error' }, '企業情報の取得に失敗しました。時間をおいて再度お試しください。'],
  ])('読み直しが %d のときは企業データとして扱わず理由を出し、保存を押せない', async (status, body, message) => {
    let getCount = 0
    const fetchMock = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url === '/api/admin/companies/7' && !init?.method) {
        getCount += 1
        return getCount === 1 ? reply(200, COMPANY) : reply(status, body)
      }
      if (url === '/api/admin/companies/7/tech-stack-search') return reply(200, {})
      throw new Error(`想定外の呼び出し: ${init?.method || 'GET'} ${url}`)
    })
    global.fetch = fetchMock as unknown as typeof fetch

    render(<PageContent />)
    expect(await screen.findByText('Go')).toBeInTheDocument()
    fireEvent.click(await screen.findByRole('button', { name: /を取得$/ }))

    expect(await screen.findByText(`${message} 表示中の内容は最新でない可能性があります。`)).toBeInTheDocument()
    // 読み込めていた内容は、エラーの応答で空にしない
    expect(screen.getByText('Go')).toBeInTheDocument()
    const saveButtons = screen.getAllByRole('button', { name: '保存' })
    expect(saveButtons.length).toBeGreaterThan(0)
    for (const b of saveButtons) expect(b).toBeDisabled()

    // 保存を伴う取得・強制更新も押せない
    const fetchBtn = screen.getByRole('button', { name: /を取得$/ })
    const refreshBtn = screen.getByRole('button', { name: '最新の情報に更新' })
    expect(fetchBtn).toBeDisabled()
    expect(refreshBtn).toBeDisabled()
    const techPostsBefore = fetchMock.mock.calls.filter((c) =>
      String(c[0]).includes('tech-stack-search'),
    ).length
    fireEvent.click(fetchBtn)
    fireEvent.click(refreshBtn)
    const techPostsAfter = fetchMock.mock.calls.filter((c) =>
      String(c[0]).includes('tech-stack-search'),
    ).length
    expect(techPostsAfter).toBe(techPostsBefore)
  })

  /** GET /api/admin/companies/7 の応答を順に返す。PUT は記録だけする */
  function mockGets(...gets: Array<() => Promise<unknown> | unknown>) {
    let i = 0
    const fetchMock = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url === '/api/admin/companies/7' && !init?.method) {
        const g = gets[Math.min(i, gets.length - 1)]
        i += 1
        return g()
      }
      if (url === '/api/admin/companies/7' && init?.method === 'PUT') return reply(200, {})
      throw new Error(`想定外の呼び出し: ${init?.method || 'GET'} ${url}`)
    })
    global.fetch = fetchMock as unknown as typeof fetch
    return fetchMock
  }

  const putCalls = (fetchMock: jest.Mock) => fetchMock.mock.calls.filter((c) => c[1]?.method === 'PUT')

  it('別の企業に切り替えたら、その企業の読み込みが終わるまで保存を押せない（前の企業の内容で上書きしない）', async () => {
    const fetchMock = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url === '/api/admin/companies/7' && !init?.method) return reply(200, COMPANY)
      if (url === '/api/admin/companies/8' && !init?.method) return new Promise(() => {})
      if (init?.method === 'PUT') return reply(200, {})
      throw new Error(`想定外の呼び出し: ${init?.method || 'GET'} ${url}`)
    })
    global.fetch = fetchMock as unknown as typeof fetch

    const { rerender } = render(<PageContent />)
    expect(await screen.findByText('Go')).toBeInTheDocument()

    mockId = '8'
    rerender(<PageContent />)
    await act(async () => {})
    expect(screen.getByLabelText('企業情報を読み込み中')).toBeInTheDocument()
    const saveButtons = screen.getAllByRole('button', { name: '保存' })
    for (const b of saveButtons) {
      expect(b).toBeDisabled()
      fireEvent.click(b)
    }
    expect(putCalls(fetchMock)).toHaveLength(0)
  })

  it.each([
    [403, { error: 'forbidden' }, 'この企業情報を見る権限がありません。'],
    [500, { error: 'internal server error' }, '企業情報の取得に失敗しました。時間をおいて再度お試しください。'],
  ])('初回の読み込みが %d のときは理由と再読み込みを出し、入力欄を出さず保存しない', async (status, body, message) => {
    const fetchMock = mockGets(() => reply(status, body))
    render(<PageContent />)
    expect(await screen.findByText(message)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '再読み込み' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /を取得$/ })).not.toBeInTheDocument()
    for (const b of screen.queryAllByRole('button', { name: '保存' })) {
      expect(b).toBeDisabled()
      fireEvent.click(b)
    }
    expect(putCalls(fetchMock)).toHaveLength(0)
  })

  it('初回の読み込みに失敗しても、再読み込みに成功すれば保存できるようになる', async () => {
    const fetchMock = mockGets(() => reply(500, { error: 'internal server error' }), () => reply(200, COMPANY))
    render(<PageContent />)
    fireEvent.click(await screen.findByRole('button', { name: '再読み込み' }))

    expect(await screen.findByText('Go')).toBeInTheDocument()
    expect(screen.queryByText(/internal server error/)).not.toBeInTheDocument()
    const saveButtons = screen.getAllByRole('button', { name: '保存' })
    for (const b of saveButtons) expect(b).toBeEnabled()
    fireEvent.click(saveButtons[0])
    await waitFor(() => expect(putCalls(fetchMock)).toHaveLength(1))
    expect(JSON.parse(putCalls(fetchMock)[0][1].body as string).tech_stack).toBe('["Go"]')
  })

  it('先に出した読み込みの応答が後から届いても、新しい読み込みの結果を上書きしない', async () => {
    let resolveOld: (v: unknown) => void = () => {}
    mockGets(
      () => reply(500, { error: 'internal server error' }),
      () => new Promise((resolve) => { resolveOld = resolve }),
      () => reply(200, { ...COMPANY, tech_stack: '["Rust"]' }),
    )
    render(<PageContent />)
    const reload = await screen.findByRole('button', { name: '再読み込み' })
    fireEvent.click(reload) // 2回目（応答が遅れる）
    fireEvent.click(reload) // 3回目（先に返る）
    expect(await screen.findByText('Rust')).toBeInTheDocument()

    await act(async () => { resolveOld(reply(200, COMPANY)) })
    expect(screen.getByText('Rust')).toBeInTheDocument()
    expect(screen.queryByText('Go')).not.toBeInTheDocument()
  })

  // T1-1: 本番の 500 は英語。英語のまま出さず日本語にする。日本語の理由はそのまま出す
  it.each([
    [500, { error: 'internal server error' }, '企業情報の取得に失敗しました。時間をおいて再度お試しください。'],
    [502, {}, '企業情報の取得に失敗しました。時間をおいて再度お試しください。'],
    [500, { error: 'データベースに接続できませんでした' }, 'データベースに接続できませんでした'],
    [404, { error: 'company not found' }, 'この企業は見つかりませんでした。企業一覧から選び直してください。'],
  ])('初回の読み込みが %d（%j）なら英語を出さず、日本語の理由を出す', async (status, body, message) => {
    mockGets(() => reply(status, body))
    render(<PageContent />)
    expect(await screen.findByText(message)).toBeInTheDocument()
    expect(screen.queryByText(/internal server error/)).not.toBeInTheDocument()
  })

  it.each([
    [500, { error: 'internal server error' }, '企業情報の保存に失敗しました。時間をおいて再度お試しください。'],
    [403, { error: 'platform admin only' }, 'この企業情報を保存する権限がありません。'],
  ])('保存が英語の %d なら保存の失敗を日本語で出す', async (status, body, message) => {
    const fetchMock = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url === '/api/admin/companies/7' && !init?.method) return reply(200, COMPANY)
      if (url === '/api/admin/companies/7' && init?.method === 'PUT') return reply(status, body)
      throw new Error(`想定外の呼び出し: ${init?.method || 'GET'} ${url}`)
    })
    global.fetch = fetchMock as unknown as typeof fetch
    render(<PageContent />)
    expect(await screen.findByText('Go')).toBeInTheDocument()
    fireEvent.click(screen.getAllByRole('button', { name: '保存' })[0])
    expect(await screen.findByText(message)).toBeInTheDocument()
    expect(screen.queryByText(body.error)).not.toBeInTheDocument()
  })

  // T1-3: 読めていない業種から作った見出し・案内（「この業界ではこの画面の登録は不要です。」）を出さない
  it('初回の読み込みに失敗したら、業種由来の見出し・案内を出さない', async () => {
    mockGets(() => reply(500, { error: 'internal server error' }))
    render(<PageContent />)
    expect(await screen.findByText('企業情報の取得に失敗しました。時間をおいて再度お試しください。')).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: '技術情報' })).toBeInTheDocument()
    expect(screen.queryByText(/^企業（/)).not.toBeInTheDocument()
    expect(screen.queryByText('この業界ではこの画面の登録は不要です。')).not.toBeInTheDocument()
  })

  it('初回の読み込み中も、業種由来の見出し・案内を出さない', async () => {
    mockGets(() => new Promise(() => {}))
    render(<PageContent />)
    await act(async () => {})
    expect(screen.getByLabelText('企業情報を読み込み中')).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: '技術情報' })).toBeInTheDocument()
    expect(screen.queryByText('この業界ではこの画面の登録は不要です。')).not.toBeInTheDocument()
  })
})

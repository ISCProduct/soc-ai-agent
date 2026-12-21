/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/companies/[id]/info/page-content'

// SOCAIAGENT-540 / #2095: 企業の会社概要（/admin/companies/[id]/info）の読み込み・編集・取得・保存の動きを固定する。
// 30個の useState を1つの reducer にまとめる変更の前後で、画面の動きが変わらないことを確かめる。

jest.mock('next/navigation', () => ({ useRouter: () => ({ replace: jest.fn() }), useParams: () => ({ id: '7' }) }))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
    getAdminFetchHeaders: () => ({ 'X-Admin': '1' }),
  },
}))

let mockRestricted = false
jest.mock('@/lib/admin/school-access', () => ({
  getAdminSchoolAccess: () => Promise.resolve({ restricted: mockRestricted }),
}))

// 別の API を呼ぶ部品・ナビゲーションの部品は、この画面のテストでは描かない
jest.mock('@/components/admin/CompanyAspectTabs', () => ({ CompanyAspectTabs: () => null }))
jest.mock('@/components/admin/CompanyUsersPanel', () => ({ CompanyUsersPanel: () => null }))

const COMPANY = {
  name: 'サンプル株式会社',
  description: '業務システムの受託開発',
  industry: '情報通信業',
  location: '東京都',
  website_url: 'https://example.com',
  founded_year: 2001,
  employee_count: 120,
  main_business: '受託開発',
  culture: 'フラット',
  work_style: 'リモート',
  tech_stack: 'Go, TypeScript',
  welfare_details: '住宅手当',
  source_type: 'official',
  source_url: 'https://example.com/about',
  data_status: 'draft',
  is_provisional: true,
  info_fetched_at: '2026-11-01T00:00:00Z',
  last_model_used: 'gpt-4o',
  last_fetch_confidence: 'high',
}

// status 0 は通信エラー（fetch が reject）。pending を渡すと、その Promise が解決するまで応答を返さない
type Reply = { status: number; body?: unknown; pending?: Promise<void> }
type Routes = Partial<Record<'get' | 'put' | 'cands' | 'webSearch' | 'force' | 'confirm', Reply | Reply[]>>

const originalFetch = global.fetch

function mockFetch(routes: Routes = {}) {
  const queues = Object.fromEntries(Object.entries(routes).map(([k, v]) => [k, Array.isArray(v) ? [...v] : [v]])) as Record<string, Reply[]>
  const next = (key: string, fallback: Reply) => {
    const q = queues[key]
    if (!q || q.length === 0) return fallback
    return q.length > 1 ? q.shift()! : q[0]
  }
  const fetchMock = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    const method = (init?.method || 'GET').toUpperCase()
    let reply: Reply
    if (url === '/api/admin/companies/7' && method === 'GET') reply = next('get', { status: 200, body: COMPANY })
    else if (url === '/api/admin/companies/7' && method === 'PUT') reply = next('put', { status: 200, body: {} })
    else if (url === '/api/admin/companies/7/corporate-number-candidates') reply = next('cands', { status: 200, body: { candidates: [] } })
    else if (url === '/api/admin/companies/web-search') reply = next('webSearch', { status: 200, body: {} })
    else if (url === '/api/admin/companies/7/fetch-info?force=true') reply = next('force', { status: 200, body: {} })
    else if (url === '/api/admin/companies/7/confirm-info') reply = next('confirm', { status: 200, body: {} })
    else throw new Error(`想定外の呼び出し: ${method} ${url}`)
    if (reply.pending) await reply.pending
    if (reply.status === 0) throw new TypeError('Failed to fetch')
    return {
      ok: reply.status >= 200 && reply.status < 300,
      status: reply.status,
      json: async () => reply.body,
      text: async () => (reply.body === undefined ? '' : JSON.stringify(reply.body)),
    }
  })
  global.fetch = fetchMock as unknown as typeof fetch
  return fetchMock
}

function bodyOf(fetchMock: jest.Mock, url: string, method = 'POST') {
  const call = fetchMock.mock.calls.filter((c) => String(c[0]) === url && (c[1]?.method || 'GET') === method).at(-1)
  return call ? JSON.parse(call[1].body as string) : undefined
}

function getCalls(fetchMock: jest.Mock) {
  return fetchMock.mock.calls.filter((c) => String(c[0]) === '/api/admin/companies/7' && !c[1]?.method)
}

async function renderLoaded() {
  render(<PageContent />)
  await waitFor(() => expect(screen.getByLabelText(/企業名/)).toHaveValue('サンプル株式会社'))
}

describe('企業の会社概要の画面', () => {
  beforeEach(() => {
    mockRestricted = false
  })

  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  it('読み込んだ企業の情報を入力欄に入れて出す', async () => {
    mockFetch()
    await renderLoaded()

    expect(screen.getByLabelText('企業概要')).toHaveValue('業務システムの受託開発')
    expect(screen.getByLabelText('業種')).toHaveValue('情報通信業')
    expect(screen.getByLabelText('所在地')).toHaveValue('東京都')
    expect(screen.getByLabelText('公式サイトURL')).toHaveValue('https://example.com')
    expect(screen.getByLabelText('設立年')).toHaveValue(2001)
    expect(screen.getByLabelText('従業員数')).toHaveValue(120)
    expect(screen.getByLabelText('主要事業内容')).toHaveValue('受託開発')
    expect(screen.getByLabelText('出典URL')).toHaveValue('https://example.com/about')
    expect(screen.getByRole('combobox', { name: '勤務スタイル' })).toHaveTextContent('リモート')
    expect(screen.getByRole('combobox', { name: '出典タイプ' })).toHaveTextContent('公式サイト')
    expect(screen.getByRole('heading', { name: 'サンプル株式会社（会社概要）' })).toBeInTheDocument()
    expect(screen.getByText(/最終取得: 会社概要/)).toHaveTextContent(/関連企業 未取得/)
  })

  it('読み込みに失敗したら、失敗を知らせる', async () => {
    const fetchMock = mockFetch()
    fetchMock.mockImplementationOnce(async () => { throw new Error('down') })
    render(<PageContent />)
    expect(await screen.findByText('企業情報の取得に失敗しました')).toBeInTheDocument()
  })

  // 再読み込みボタンのクリックイベントが「入力中の法人番号を残す」引数として渡らないこと（develop との統合で入る経路）
  it('初回の読み込みに失敗したあと、再読み込みで法人番号を含む企業情報が入る', async () => {
    mockFetch({ get: [
      { status: 500, body: { error: 'internal server error' } },
      { status: 200, body: { ...COMPANY, corporate_number: '1234567890123' } },
    ] })
    render(<PageContent />)
    fireEvent.click(await screen.findByRole('button', { name: '再読み込み' }))
    expect(await screen.findByLabelText('法人番号（13桁）')).toHaveValue('1234567890123')
  })

  // SOCAIAGENT-928: 403/500 の応答を企業データとして読み込むと、空の企業として表示され、保存で空に上書きしうる
  // 500 の本文には内部情報が含まれうるため、固定文言を出す。
  it.each([
    [403, { error: 'forbidden' }, 'この企業情報を見る権限がありません。'],
    [500, { error: 'internal server error' }, '企業情報の取得に失敗しました。時間をおいて再度お試しください。'],
    [500, { error: 'データベースに接続できませんでした' }, '企業情報の取得に失敗しました。時間をおいて再度お試しください。'],
  ])('初回の読み込みが %d のときは理由と再読み込みを出し、入力欄と保存を出さない', async (status, body, message) => {
    const fetchMock = mockFetch({ get: { status, body } })
    render(<PageContent />)
    expect(await screen.findByText(message)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '再読み込み' })).toBeInTheDocument()
    expect(screen.queryByLabelText(/企業名/)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '手入力のみ保存（メタデータ更新なし）' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '確定して保存' })).not.toBeInTheDocument()
    expect(fetchMock.mock.calls.some((c) => c[1]?.method === 'PUT')).toBe(false)
  })

  it('初回の読み込みに失敗したら、読めていない企業名・業種から作った見出しや案内を出さない', async () => {
    mockFetch({ get: { status: 500, body: { error: 'internal server error' } } })
    render(<PageContent />)
    expect(await screen.findByText('企業情報の取得に失敗しました。時間をおいて再度お試しください。')).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: '会社概要' })).toBeInTheDocument()
    expect(screen.queryByText('企業（会社概要）')).not.toBeInTheDocument()
    expect(screen.queryByText(/業種「/)).not.toBeInTheDocument()
    expect(screen.queryByText(/「技術情報」の登録は不要です/)).not.toBeInTheDocument()
  })

  it.each([
    ['空', undefined],
    ['null', null],
  ])('200 でも本文が%sなら描画を壊さず読み込み失敗を出す', async (_label, body) => {
    mockFetch({ get: { status: 200, body } })
    render(<PageContent />)
    expect(await screen.findByText('企業情報の取得に失敗しました')).toBeInTheDocument()
    expect(screen.queryByLabelText(/企業名/)).not.toBeInTheDocument()
  })

  it('読み直しに失敗したら入力欄は残し、最新でない可能性を添えて、企業名を入力しても保存を押せない', async () => {
    const fetchMock = mockFetch({ get: [{ status: 200, body: COMPANY }, { status: 500, body: { error: 'internal server error' } }] })
    await renderLoaded()
    // 強制再取得のあとの読み直しが 500
    fireEvent.click(screen.getByRole('button', { name: '強制再取得して保存' }))
    expect(await screen.findByText('企業情報の取得に失敗しました。時間をおいて再度お試しください。 表示中の内容は最新でない可能性があります。')).toBeInTheDocument()

    // 読み込めていた内容は残す
    expect(screen.getByLabelText('所在地')).toHaveValue('東京都')
    // 企業名を入れても（!name.trim() で無効になっているだけではない）保存できない
    fireEvent.change(screen.getByLabelText(/企業名/), { target: { value: '別の名前株式会社' } })
    expect(screen.getByLabelText(/企業名/)).toHaveValue('別の名前株式会社')
    const save = screen.getByRole('button', { name: '手入力のみ保存（メタデータ更新なし）' })
    expect(save).toBeDisabled()
    fireEvent.click(save)
    expect(fetchMock.mock.calls.some((c) => c[1]?.method === 'PUT')).toBe(false)

    // 保存を伴う強制再取得も押せない（読み直し失敗後に FetchAndSave へ到達しない）
    const force = screen.getByRole('button', { name: '強制再取得して保存' })
    expect(force).toBeDisabled()
    const forcePostsBefore = fetchMock.mock.calls.filter(
      (c) => String(c[0]).includes('fetch-info?force=true') && c[1]?.method === 'POST',
    ).length
    fireEvent.click(force)
    const forcePostsAfter = fetchMock.mock.calls.filter(
      (c) => String(c[0]).includes('fetch-info?force=true') && c[1]?.method === 'POST',
    ).length
    expect(forcePostsAfter).toBe(forcePostsBefore)
  })

  it('システム管理者は、編集した内容を手入力で保存できる（掲載状態・暫定も送る）', async () => {
    const fetchMock = mockFetch()
    await renderLoaded()

    fireEvent.change(screen.getByLabelText('所在地'), { target: { value: '大阪府' } })
    fireEvent.change(screen.getByLabelText('設立年'), { target: { value: '1999' } })
    fireEvent.click(await screen.findByRole('button', { name: '手入力のみ保存（メタデータ更新なし）' }))

    expect(await screen.findByText('保存しました')).toBeInTheDocument()
    expect(bodyOf(fetchMock, '/api/admin/companies/7', 'PUT')).toEqual({
      name: 'サンプル株式会社',
      description: '業務システムの受託開発',
      industry: '情報通信業',
      location: '大阪府',
      website_url: 'https://example.com',
      founded_year: 1999,
      employee_count: 120,
      main_business: '受託開発',
      culture: 'フラット',
      work_style: 'リモート',
      tech_stack: 'Go, TypeScript',
      welfare_details: '住宅手当',
      source_type: 'official',
      source_url: 'https://example.com/about',
      is_provisional: true,
      data_status: 'draft',
    })
  })

  it('手入力の保存に失敗したら、サーバーの文言を出す', async () => {
    mockFetch({ put: { status: 403, body: { error: '権限がありません' } } })
    await renderLoaded()
    fireEvent.click(await screen.findByRole('button', { name: '手入力のみ保存（メタデータ更新なし）' }))
    expect(await screen.findByText('権限がありません')).toBeInTheDocument()
  })

  it('手入力の保存が英語の 500 なら、英語を出さず保存の失敗を日本語で出す', async () => {
    mockFetch({ put: { status: 500, body: { error: 'internal server error' } } })
    await renderLoaded()
    fireEvent.click(await screen.findByRole('button', { name: '手入力のみ保存（メタデータ更新なし）' }))
    expect(await screen.findByText('企業情報の保存に失敗しました。時間をおいて再度お試しください。')).toBeInTheDocument()
    expect(screen.queryByText('internal server error')).not.toBeInTheDocument()
  })

  it('担当校つきの管理者には、手入力の保存・掲載状態・暫定を出さず、システム管理者に頼むよう案内する', async () => {
    mockRestricted = true
    mockFetch()
    await renderLoaded()
    expect(screen.getByText(/手入力での保存はシステム管理者のみ行えます/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '手入力のみ保存（メタデータ更新なし）' })).not.toBeInTheDocument()
    expect(screen.queryByRole('combobox', { name: 'ステータス' })).not.toBeInTheDocument()
  })

  it('プレビュー取得は保存せず入力欄だけ変え、確定して保存で、編集後の内容と取得の情報（モデル・信頼度・版）を送る', async () => {
    const fetchMock = mockFetch({
      webSearch: { status: 200, body: { description: 'AIが取得した概要', founded_year: 2005, source: 'web_search', model_used: 'gpt-4o-mini', confidence: 'medium', prompt_version: 'company-t1' } },
    })
    await renderLoaded()

    fireEvent.click(screen.getByRole('button', { name: 'プレビュー取得（未保存）' }))
    expect(await screen.findByText(/プレビュー取得が完了しました/)).toBeInTheDocument()
    expect(screen.getByText(/まだ下書きの取得結果です/)).toBeInTheDocument()
    expect(bodyOf(fetchMock, '/api/admin/companies/web-search')).toEqual({ name: 'サンプル株式会社', website_url: 'https://example.com' })
    expect(screen.getByLabelText('企業概要')).toHaveValue('AIが取得した概要')
    expect(screen.getByLabelText('設立年')).toHaveValue(2005)
    // 空の項目では上書きしない
    expect(screen.getByLabelText('所在地')).toHaveValue('東京都')

    fireEvent.change(screen.getByLabelText('企業概要'), { target: { value: '手で直した概要' } })
    fireEvent.click(screen.getByRole('button', { name: '確定して保存' }))

    expect(await screen.findByText('プレビュー内容を確定して保存しました。')).toBeInTheDocument()
    expect(bodyOf(fetchMock, '/api/admin/companies/7/confirm-info')).toEqual({
      description: '手で直した概要',
      industry: '情報通信業',
      location: '東京都',
      website_url: 'https://example.com',
      founded_year: 2005,
      employee_count: 120,
      main_business: '受託開発',
      culture: 'フラット',
      work_style: 'リモート',
      tech_stack: 'Go, TypeScript',
      welfare_details: '住宅手当',
      source: 'web_search',
      source_url: 'https://example.com/about',
      model_used: 'gpt-4o-mini',
      confidence: 'medium',
      prompt_version: 'company-t1',
    })
    // 確定したら読み直す
    await waitFor(() => expect(getCalls(fetchMock)).toHaveLength(2))
  })

  it('プレビュー取得の前は「確定して保存」を押せない。取得に失敗したらサーバーの文言を出す', async () => {
    mockFetch({ webSearch: { status: 429, body: { error: '取得の上限に達しました' } } })
    await renderLoaded()
    expect(screen.getByRole('button', { name: '確定して保存' })).toBeDisabled()

    fireEvent.click(screen.getByRole('button', { name: 'プレビュー取得（未保存）' }))
    expect(await screen.findByText('取得の上限に達しました')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '確定して保存' })).toBeDisabled()
  })

  it('企業名が空なら、プレビュー取得と手入力の保存を押せない', async () => {
    mockFetch()
    await renderLoaded()
    fireEvent.change(screen.getByLabelText(/企業名/), { target: { value: '  ' } })
    expect(screen.getByRole('button', { name: 'プレビュー取得（未保存）' })).toBeDisabled()
    expect(screen.getByRole('button', { name: '手入力のみ保存（メタデータ更新なし）' })).toBeDisabled()
  })

  it.each([
    [{ budget_exceeded: true }, /月次 Search 予算超過のため/],
    [{ from_cache: true, skip_reason: 'ttl' }, /TTL 内のためキャッシュを返却しました/],
    [{}, 'DBへ強制再取得・保存しました。'],
  ])('強制再取得の応答 %p に合わせて知らせ、読み直す', async (body, message) => {
    const fetchMock = mockFetch({ force: { status: 200, body } })
    await renderLoaded()
    fireEvent.click(screen.getByRole('button', { name: '強制再取得して保存' }))
    expect(await screen.findByText(message)).toBeInTheDocument()
    await waitFor(() => expect(getCalls(fetchMock)).toHaveLength(2))
  })

  it('出典の信頼度が低い・LLM 由来なら注意を出す', async () => {
    mockFetch({ get: { status: 200, body: { ...COMPANY, last_fetch_confidence: 'low' } } })
    await renderLoaded()
    expect(screen.getByText(/出典の信頼度が低めです/)).toBeInTheDocument()
  })

  it('公開中の企業は、公開中であることを出す。掲載状態と暫定を変えて保存できる', async () => {
    const fetchMock = mockFetch({ get: { status: 200, body: { ...COMPANY, data_status: 'published', is_provisional: false } } })
    await renderLoaded()
    expect(screen.getByText(/この企業は公開中です/)).toBeInTheDocument()

    fireEvent.mouseDown(screen.getByRole('combobox', { name: '暫定データ' }))
    fireEvent.click(within(await screen.findByRole('listbox')).getByRole('option', { name: '暫定' }))
    fireEvent.click(screen.getByRole('button', { name: '手入力のみ保存（メタデータ更新なし）' }))

    await screen.findByText('保存しました')
    expect(bodyOf(fetchMock, '/api/admin/companies/7', 'PUT')).toMatchObject({ is_provisional: true, data_status: 'published' })
  })

  describe('法人番号の候補（SOCAIAGENT-827）', () => {
    const CAND = { corporate_number: '6700012345678', name: 'サンプル株式会社', address: '東京都渋谷区' }

    it('候補を探して表示し、選んだ番号だけを保存する（自動では確定しない）', async () => {
      const fetchMock = mockFetch({ cands: { status: 200, body: { candidates: [CAND] } } })
      await renderLoaded()
      fireEvent.click(await screen.findByRole('button', { name: '候補を探す' }))
      expect(await screen.findByText(/6700012345678・東京都渋谷区/)).toBeInTheDocument()
      expect(bodyOf(fetchMock, '/api/admin/companies/7', 'PUT')).toBeUndefined()

      fireEvent.click(screen.getByRole('button', { name: /この番号で確定/ }))
      expect(await screen.findByText('法人番号を確定しました')).toBeInTheDocument()
      expect(bodyOf(fetchMock, '/api/admin/companies/7', 'PUT')).toEqual({ corporate_number: '6700012345678' })
      expect(screen.getByLabelText('法人番号（13桁）')).toHaveValue('6700012345678')
    })

    it.each([
      ['API 未設定', { message: '法人番号 API が未設定のため候補を出せません。手入力してください' }],
      ['接続障害', { error: 'サーバーが再起動中か一時的に接続できませんでした。数秒待って再度お試しください。' }],
    ])('503（%s）はサーバーの文言で知らせる（接続障害を未設定と出さない）', async (_label, body) => {
      mockFetch({ cands: { status: 503, body } })
      await renderLoaded()
      fireEvent.click(await screen.findByRole('button', { name: '候補を探す' }))
      expect(await screen.findByText(Object.values(body)[0])).toBeInTheDocument()
    })

    it('候補確定が通信エラーなら、候補を残して失敗を知らせる', async () => {
      mockFetch({ cands: { status: 200, body: { candidates: [CAND] } }, put: { status: 0 } })
      await renderLoaded()
      fireEvent.click(await screen.findByRole('button', { name: '候補を探す' }))
      fireEvent.click(await screen.findByRole('button', { name: /この番号で確定/ }))
      expect(await screen.findByText(/法人番号の保存中に通信エラーが発生しました/)).toBeInTheDocument()
      expect(screen.getByRole('button', { name: /この番号で確定/ })).toBeEnabled()
      expect(screen.getByLabelText('法人番号（13桁）')).toHaveValue('')
    })

    it('候補の確定中は、確定ボタンと手入力の保存を押せない', async () => {
      let release = () => {}
      const pending = new Promise<void>((r) => { release = r })
      mockFetch({ cands: { status: 200, body: { candidates: [CAND] } }, put: { status: 200, body: {}, pending } })
      await renderLoaded()
      fireEvent.click(await screen.findByRole('button', { name: '候補を探す' }))
      fireEvent.click(await screen.findByRole('button', { name: /この番号で確定/ }))
      await waitFor(() => expect(screen.getByRole('button', { name: /この番号で確定/ })).toBeDisabled())
      expect(screen.getByRole('button', { name: '手入力のみ保存（メタデータ更新なし）' })).toBeDisabled()
      release()
      expect(await screen.findByText('法人番号を確定しました')).toBeInTheDocument()
    })

    it('法人番号を変えていない保存では番号を送らない（変えたときだけ送る）', async () => {
      const fetchMock = mockFetch({ get: { status: 200, body: { ...COMPANY, corporate_number: '1234567890123' } } })
      await renderLoaded()
      fireEvent.click(await screen.findByRole('button', { name: '手入力のみ保存（メタデータ更新なし）' }))
      await screen.findByText('保存しました')
      expect(bodyOf(fetchMock, '/api/admin/companies/7', 'PUT')).not.toHaveProperty('corporate_number')

      fireEvent.change(screen.getByLabelText('法人番号（13桁）'), { target: { value: '6700012345678' } })
      fireEvent.click(screen.getByRole('button', { name: '手入力のみ保存（メタデータ更新なし）' }))
      await waitFor(() => expect(bodyOf(fetchMock, '/api/admin/companies/7', 'PUT')).toMatchObject({ corporate_number: '6700012345678' }))
    })

    it('確定して保存しても、未保存の法人番号は消さず、別途保存が要ると知らせる', async () => {
      mockFetch({ webSearch: { status: 200, body: { description: 'AIが取得した概要' } } })
      await renderLoaded()
      fireEvent.click(screen.getByRole('button', { name: 'プレビュー取得（未保存）' }))
      await screen.findByText(/プレビュー取得が完了しました/)
      fireEvent.change(screen.getByLabelText('法人番号（13桁）'), { target: { value: '6700012345678' } })
      fireEvent.click(screen.getByRole('button', { name: '確定して保存' }))
      expect(await screen.findByText(/法人番号はまだ保存されていません/)).toBeInTheDocument()
      expect(screen.getByLabelText('法人番号（13桁）')).toHaveValue('6700012345678')
    })

    it('0件なら手入力を案内する。担当校つき管理者には候補ボタンを出さない', async () => {
      mockFetch()
      await renderLoaded()
      fireEvent.click(await screen.findByRole('button', { name: '候補を探す' }))
      expect(await screen.findByText(/候補が見つかりませんでした/)).toBeInTheDocument()
    })

    it('担当校つき管理者には候補ボタンを出さない', async () => {
      mockRestricted = true
      mockFetch()
      await renderLoaded()
      await screen.findByLabelText('法人番号（13桁）')
      expect(screen.queryByRole('button', { name: '候補を探す' })).toBeNull()
    })
  })
})

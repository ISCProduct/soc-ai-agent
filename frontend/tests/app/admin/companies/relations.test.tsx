/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/companies/[id]/relations/page-content'

// SOCAIAGENT-552: 企業の関連企業の画面（取得・確認・確定保存・強制再取得・一覧の編集）を、分ける前後で同じに保つ

jest.mock('next/navigation', () => {
  const params = { id: '7' }
  return {
    useRouter: () => ({ replace: jest.fn() }),
    useParams: () => params,
  }
})
jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ is_admin: true }),
    getAdminFetchHeaders: () => ({ 'X-Admin-Email': 'admin@example.com' }),
  },
}))
// 相関図は next/dynamic（ssr: false）。描画されたことと、取り直しの key だけ分かればよい
jest.mock('next/dynamic', () => () => {
  function GraphStub({ companyId }: { companyId: number }) {
    return <div data-testid="relation-graph">{companyId}</div>
  }
  return GraphStub
})
jest.mock('@/components/admin/CompanyAspectTabs', () => ({
  CompanyAspectTabs: () => <nav aria-label="企業の観点" />,
}))

type Reply = { status?: number; body: unknown }

const SAVED = {
  relations: [
    { name: '子会社A株式会社', relation_type: 'capital_subsidiary', ratio: 100, description: '完全子会社' },
    { name: '取引先B株式会社', relation_type: 'business_partner', description: '' },
    // 曖昧な社名は、読み込むときに一覧から外す
    { name: '不明', relation_type: 'business_partner', description: '' },
  ],
  market_info: { is_listed: true, market_type: 'prime', stock_code: '1234' },
  source: 'gbiz',
  model_used: 'gpt-4o',
  confidence: 'high',
}

const originalFetch = global.fetch
afterEach(() => {
  global.fetch = originalFetch
})

/** URL ごとの応答。同じ URL に複数回答えるときは配列で順に返す */
function mockFetch(routes: Record<string, Reply | Reply[]>) {
  const calls: { url: string; method: string; body?: unknown }[] = []
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    const method = init?.method ?? 'GET'
    calls.push({ url, method, body: init?.body ? JSON.parse(String(init.body)) : undefined })
    const route = routes[`${method} ${url}`]
    const reply = Array.isArray(route) ? (route.length > 1 ? route.shift()! : route[0]) : route
    if (!reply) throw new Error(`想定外の呼び出し: ${method} ${url}`)
    const status = reply.status ?? 200
    return { ok: status < 400, status, json: async () => reply.body }
  }) as unknown as typeof fetch
  return calls
}

const BASE = {
  'GET /api/admin/companies/7': { body: { name: 'テスト株式会社', industry: 'IT', website_url: 'https://example.com', relations_fetched_at: null } },
  'POST /api/admin/companies/7/fetch-relations?cache_only=true': { body: SAVED },
}

describe('企業の関連企業の画面', () => {
  it('企業名を見出しに出し、保存済みの関連企業を分類ごとに並べる（曖昧な社名は外す）', async () => {
    mockFetch(BASE)
    render(<PageContent />)
    expect(await screen.findByRole('heading', { name: 'テスト株式会社（関連企業）' })).toBeInTheDocument()
    expect(await screen.findByDisplayValue('子会社A株式会社')).toBeInTheDocument()
    expect(screen.getByDisplayValue('取引先B株式会社')).toBeInTheDocument()
    expect(screen.queryByDisplayValue('不明')).not.toBeInTheDocument()
    expect(screen.getByText('資本関係（子会社・関連会社）')).toBeInTheDocument()
    expect(screen.getByText('取引関係')).toBeInTheDocument()
    // 取引内容が空の取引先は「主要取引先」と表示する
    expect(screen.getByText('主要取引先')).toBeInTheDocument()
    expect(screen.getByText('未入力のため一覧・図では「主要取引先」と表示されます')).toBeInTheDocument()
    // 相関図は企業の ID で描く。最終取得が無ければ「未取得」
    expect(screen.getByTestId('relation-graph')).toHaveTextContent('7')
    expect(screen.getAllByText(/未取得/).length).toBeGreaterThan(0)
    // 詳しい取得情報
    expect(screen.getByText('取得元: gbiz')).toBeInTheDocument()
    expect(screen.getByText('確信度: high')).toBeInTheDocument()
    expect(screen.getByText('モデル: gpt-4o')).toBeInTheDocument()
  })

  it('保存済みが無いときは、一覧に案内を出す。下書きが無いうちは「確定して保存」を押せない', async () => {
    mockFetch({ ...BASE, 'POST /api/admin/companies/7/fetch-relations?cache_only=true': { status: 404, body: {} } })
    render(<PageContent />)
    expect(await screen.findByText('まだ関連企業がありません。「情報を取得して確認」か「行を追加」で登録できます。')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '確定して保存' })).toBeDisabled()
  })

  it('「情報を取得して確認」で下書きを取り、確定すると、曖昧な社名を除いて保存する', async () => {
    const calls = mockFetch({
      ...BASE,
      'POST /api/admin/companies/web-search-relations': {
        body: { relations: [{ name: '新しい取引先C株式会社', relation_type: 'business_partner', description: '主要取引先 決済代行' }], source: 'web', confidence: 'medium', model_used: 'gpt-4o-mini' },
      },
      'POST /api/admin/companies/7/confirm-relations': { body: { saved_count: 1 } },
    })
    render(<PageContent />)
    await screen.findByDisplayValue('子会社A株式会社')

    fireEvent.click(screen.getByRole('button', { name: '情報を取得して確認' }))
    expect(await screen.findByText('プレビュー取得が完了しました。内容を確認・修正してから「確定して保存」してください。')).toBeInTheDocument()
    expect(screen.getByText(/まだ下書きの取得結果です/)).toBeInTheDocument()
    expect(calls.find((c) => c.url === '/api/admin/companies/web-search-relations')?.body).toEqual({ name: 'テスト株式会社', website_url: 'https://example.com' })
    expect(screen.getByDisplayValue('新しい取引先C株式会社')).toBeInTheDocument()

    // 行を足して空のまま確定すると、空の社名は保存しない
    fireEvent.click(screen.getByRole('button', { name: '行を追加' }))
    fireEvent.click(screen.getByRole('button', { name: '確定して保存' }))
    expect(await screen.findByText('内容を確定して保存しました（1件）（曖昧な社名 1 件は保存対象外としました）。')).toBeInTheDocument()
    const confirm = calls.find((c) => c.url === '/api/admin/companies/7/confirm-relations')
    expect(confirm?.body).toMatchObject({
      relations: [{ name: '新しい取引先C株式会社', relation_type: 'business_partner' }],
      market_info: { is_listed: true, market_type: 'prime', stock_code: '1234' },
      source: 'web',
      model_used: 'gpt-4o-mini',
      confidence: 'medium',
    })
    expect(screen.queryByText(/まだ下書きの取得結果です/)).not.toBeInTheDocument()
  })

  it('取得に失敗したら、応答のエラーの文言を出す', async () => {
    mockFetch({ ...BASE, 'POST /api/admin/companies/web-search-relations': { status: 500, body: { error: '検索の上限に達しました' } } })
    render(<PageContent />)
    await screen.findByDisplayValue('子会社A株式会社')
    fireEvent.click(screen.getByRole('button', { name: '情報を取得して確認' }))
    expect(await screen.findByText('検索の上限に達しました')).toBeInTheDocument()
  })

  it.each([
    ['上限に達したとき', { budget_exceeded: true }, '月次の情報取得上限に達しているため、保存済みの情報のみ表示しています。コスト画面を確認するか、時間をおいて再度お試しください。'],
    ['最近取得していたとき', { from_cache: true, skip_reason: 'ttl' }, '最近取得した情報があるため、保存済みの内容を表示しています。最新にしたい場合は「最新の情報に更新」を使ってください。'],
    ['更新して保存したとき', { saved_count: 3 }, '関連企業情報を更新して保存しました（3件）。'],
  ])('「最新の情報に更新」で、%s の文言を出す', async (_label, body, message) => {
    const calls = mockFetch({ ...BASE, 'POST /api/admin/companies/7/fetch-relations?force=true': { body } })
    render(<PageContent />)
    await screen.findByDisplayValue('子会社A株式会社')
    fireEvent.click(screen.getByRole('button', { name: '最新の情報に更新' }))
    expect(await screen.findByText(message)).toBeInTheDocument()
    // 保存後は企業情報を取り直す
    await waitFor(() => expect(calls.filter((c) => c.url === '/api/admin/companies/7').length).toBe(2))
  })

  it('一覧の行は、社名・種類を編集でき、削除できる。市場情報も確定の本文に入る', async () => {
    const calls = mockFetch({
      ...BASE,
      'POST /api/admin/companies/web-search-relations': { body: {} },
      'POST /api/admin/companies/7/confirm-relations': { body: { saved_count: 1 } },
    })
    render(<PageContent />)
    await screen.findByDisplayValue('子会社A株式会社')

    fireEvent.change(screen.getByDisplayValue('子会社A株式会社'), { target: { value: '子会社AA株式会社' } })
    expect(screen.getByDisplayValue('子会社AA株式会社')).toBeInTheDocument()
    // 取引先Bの行を削除する
    const partner = screen.getByDisplayValue('取引先B株式会社').closest('.MuiStack-root')?.parentElement?.parentElement as HTMLElement
    fireEvent.click(within(partner).getByRole('button', { name: '削除' }))
    expect(screen.queryByDisplayValue('取引先B株式会社')).not.toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('証券コード'), { target: { value: '9999' } })
    fireEvent.click(screen.getByRole('button', { name: '情報を取得して確認' }))
    await screen.findByText(/プレビュー取得が完了しました/)
    fireEvent.click(screen.getByRole('button', { name: '確定して保存' }))
    await screen.findByText(/内容を確定して保存しました/)
    expect(calls.find((c) => c.url === '/api/admin/companies/7/confirm-relations')?.body).toMatchObject({
      relations: [{ name: '子会社AA株式会社', relation_type: 'capital_subsidiary', ratio: 100, description: '完全子会社' }],
      market_info: { stock_code: '9999' },
    })
  })
})

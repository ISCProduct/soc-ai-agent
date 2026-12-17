/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, within } from '@testing-library/react'
import PageContent from '@/app/company/[id]/page-content'

// SOCAIAGENT-547 / #2090: 企業詳細（/company/[id]）の読み込み中・見つからない・失敗・未登録の項目の表示と、
// 相関図の遅延読み込み（next/dynamic）を確かめる。タブの対応は page-content.test.tsx、古い応答の破棄は
// page-content-stale.test.tsx で確かめている。

const mockBack = jest.fn()
const mockPush = jest.fn()
jest.mock('next/navigation', () => ({
  useParams: () => ({ id: '1' }),
  useRouter: () => ({ back: mockBack, push: mockPush }),
}))

// 先輩の進路実績は別の API を呼ぶ部品。ここでは描かない
jest.mock('@/components/company/GraduateOutcomeCard', () => ({ GraduateOutcomeCard: () => null }))

// next/dynamic に渡された設定を取っておき、読み込みの途中の表示（loading）をそのまま描く。
// dynamic() は画面のモジュールを読み込んだとき（このファイルの変数より先）に呼ばれるので、globalThis に置く
type DynamicOptions = { ssr?: boolean; loading?: () => React.ReactNode }
const dynamicStore = globalThis as typeof globalThis & { __companyDiagramDynamic?: DynamicOptions }
jest.mock('next/dynamic', () => (_loader: unknown, options: DynamicOptions) => {
  ;(globalThis as typeof globalThis & { __companyDiagramDynamic?: DynamicOptions }).__companyDiagramDynamic = options
  return function DiagramLoading() {
    return <>{options.loading?.()}</>
  }
})

type Reply = { status: number; body?: unknown } | Error

const originalFetch = global.fetch

function mockFetch(detail: Reply | Reply[], jobs: Reply | Reply[] = { status: 200, body: { positions: [] } }) {
  const details = Array.isArray(detail) ? [...detail] : [detail]
  const jobReplies = Array.isArray(jobs) ? [...jobs] : [jobs]
  const fetchMock = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
    const url = String(input)
    const replies = url === '/api/companies/1' ? details : jobReplies
    const reply = replies.length > 1 ? replies.shift()! : replies[0]
    if (reply instanceof Error) throw reply
    return { ok: reply.status >= 200 && reply.status < 300, status: reply.status, json: async () => reply.body }
  })
  global.fetch = fetchMock as unknown as typeof fetch
  return fetchMock
}

const FULL = {
  id: 1,
  name: 'サンプル株式会社',
  industry: '情報通信業',
  location: '東京都千代田区',
  description: '業務システムの受託開発をしています。',
  tech_stack: JSON.stringify(['Go', 'TypeScript']),
  infra_stack: JSON.stringify(['AWS']),
  cicd_tools: JSON.stringify(['GitHub Actions']),
  development_style: 'アジャイル',
  matchScore: 87,
  tags: ['リモート可'],
  projectTypes: ['Web アプリ'],
  salary: '月給 25万円〜',
  benefits: ['住宅手当'],
  culture: ['フレックス'],
  founded_year: 2001,
  website_url: 'https://example.com',
  parentCompany: '親ホールディングス',
  subsidiaries: ['子テック'],
  partnerships: ['取引先A'],
}

describe('企業詳細の画面の状態', () => {
  beforeEach(() => {
    mockBack.mockClear()
    mockPush.mockClear()
  })

  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  it('取得の途中は「読み込み中...」を出す', async () => {
    global.fetch = jest.fn(() => new Promise(() => {})) as unknown as typeof fetch
    render(<PageContent />)
    expect(screen.getByText('読み込み中...')).toBeInTheDocument()
  })

  it('企業が無い（404）ときは「企業が見つかりません」と戻るボタンを出す', async () => {
    mockFetch({ status: 404 })
    render(<PageContent />)
    expect(await screen.findByText('企業が見つかりません')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '戻る' }))
    expect(mockBack).toHaveBeenCalledTimes(1)
  })

  it('応答が企業の形でない（id が無い）ときも「企業が見つかりません」にする', async () => {
    mockFetch({ status: 200, body: { name: 'id の無い応答' } })
    render(<PageContent />)
    expect(await screen.findByText('企業が見つかりません')).toBeInTheDocument()
  })

  it('サーバーのエラー（500）のときは失敗を知らせ、再試行で取り直して表示する', async () => {
    const fetchMock = mockFetch([{ status: 500 }, { status: 200, body: FULL }])
    render(<PageContent />)

    expect(await screen.findByText('企業情報の取得に失敗しました')).toBeInTheDocument()
    expect(screen.getByText('ネットワークまたはサーバーエラーが発生しました')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '再試行' }))
    expect(await screen.findByRole('heading', { name: 'サンプル株式会社' })).toBeInTheDocument()
    expect(fetchMock.mock.calls.filter((c) => String(c[0]) === '/api/companies/1')).toHaveLength(2)
  })

  it('通信が失敗したときも失敗を知らせ、ログに残す。戻るで前の画面へ戻る', async () => {
    const consoleError = jest.spyOn(console, 'error').mockImplementation(() => {})
    mockFetch(new Error('network down'))
    render(<PageContent />)

    expect(await screen.findByText('企業情報の取得に失敗しました')).toBeInTheDocument()
    expect(consoleError).toHaveBeenCalledWith('Failed to fetch company details:', expect.any(Error))
    fireEvent.click(screen.getByRole('button', { name: '戻る' }))
    expect(mockBack).toHaveBeenCalledTimes(1)
  })

  it('項目が未登録の企業は、それぞれ「未登録」などを出し、公式サイト・募集職種は出さない', async () => {
    mockFetch({ status: 200, body: { id: 1, name: '情報の少ない株式会社' } })
    render(<PageContent />)

    expect(await screen.findByRole('heading', { name: '情報の少ない株式会社' })).toBeInTheDocument()
    expect(screen.getByText('業種未登録')).toBeInTheDocument()
    expect(screen.getByText('概要未登録')).toBeInTheDocument()
    expect(screen.getByText('技術情報未登録')).toBeInTheDocument()
    expect(screen.getByText('給与情報未登録')).toBeInTheDocument()
    // プロジェクトタイプ・企業文化
    expect(screen.getAllByText('未登録')).toHaveLength(2)
    expect(screen.getByText('設立: —')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /公式サイト/ })).not.toBeInTheDocument()
    expect(screen.queryByText('募集職種')).not.toBeInTheDocument()
    expect(screen.queryByText('親会社')).not.toBeInTheDocument()
  })

  it('登録された情報（技術・待遇・関連会社・公式サイト）を出し、面接練習へ進める', async () => {
    mockFetch({ status: 200, body: FULL })
    render(<PageContent />)

    expect(await screen.findByRole('heading', { name: 'サンプル株式会社' })).toBeInTheDocument()
    expect(screen.getByText('87%')).toBeInTheDocument()
    for (const text of ['Go', 'TypeScript', 'AWS', 'GitHub Actions', 'アジャイル', '月給 25万円〜', '住宅手当', '設立: 2001年', '親ホールディングス', '• 子テック', '• 取引先A', 'リモート可']) {
      expect(screen.getByText(text)).toBeInTheDocument()
    }
    expect(screen.queryByText('技術情報未登録')).not.toBeInTheDocument()

    // 公式サイトは上と下の2か所。新しいタブで開く
    const links = screen.getAllByRole('link', { name: /公式サイト/ })
    expect(links).toHaveLength(2)
    for (const link of links) {
      expect(link).toHaveAttribute('href', 'https://example.com/')
      expect(link).toHaveAttribute('target', '_blank')
      expect(link).toHaveAttribute('rel', 'noopener noreferrer')
    }

    fireEvent.click(screen.getByRole('button', { name: 'この企業で面接練習' }))
    // 面接ページは company_name が無いと企業を事前選択しないので、企業名と業種も引き継ぐ
    const query = new URLSearchParams({ company_id: '1', company_name: 'サンプル株式会社', industry: '情報通信業' })
    expect(mockPush).toHaveBeenCalledWith(`/interview?${query.toString()}`)
  })

  it.each([
    ['{ positions }', { positions: [{ id: 5, title: 'Web エンジニア', employment_type: '正社員', work_location: '東京', job_category: { name: '開発' }, description: '自社サービスの開発' }] }],
    ['{ data: { positions } }', { data: { positions: [{ id: 5, title: 'Web エンジニア', employment_type: '正社員', work_location: '東京', job_category: { name: '開発' }, description: '自社サービスの開発' }] } }],
  ])('募集職種は %s のどちらの形の応答でも出す', async (_label, body) => {
    mockFetch({ status: 200, body: FULL }, { status: 200, body })
    render(<PageContent />)

    const title = await screen.findByText('Web エンジニア')
    const card = title.closest('.MuiCard-root') as HTMLElement
    expect(within(card).getByText('募集職種')).toBeInTheDocument()
    expect(within(card).getByText('開発 / 正社員 / 東京')).toBeInTheDocument()
    expect(within(card).getByText('自社サービスの開発')).toBeInTheDocument()
  })

  it('募集職種の取得に失敗しても、企業の情報はそのまま出す', async () => {
    mockFetch({ status: 200, body: FULL }, new Error('job positions down'))
    render(<PageContent />)
    expect(await screen.findByRole('heading', { name: 'サンプル株式会社' })).toBeInTheDocument()
    const section = within(screen.getByRole('region', { name: '募集職種' }))
    expect(await section.findByRole('alert')).toHaveTextContent('求人情報を読み込めませんでした')
    expect(section.getByRole('button', { name: '再読み込み' })).toBeInTheDocument()
  })

  it('HTTPエラーの後に募集職種だけを再読み込みできる', async () => {
    const fetchMock = mockFetch({ status: 200, body: FULL }, [
      { status: 500 },
      { status: 200, body: { positions: [{ id: 5, title: 'Web エンジニア' }] } },
    ])
    render(<PageContent />)

    await screen.findByRole('heading', { name: 'サンプル株式会社' })
    const section = within(screen.getByRole('region', { name: '募集職種' }))
    expect(await section.findByRole('alert')).toHaveTextContent('求人情報を読み込めませんでした')
    fireEvent.click(section.getByRole('button', { name: '再読み込み' }))

    expect(section.getByRole('status', { name: '求人情報を読み込み中' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'サンプル株式会社' })).toBeInTheDocument()
    expect(await section.findByText('Web エンジニア')).toBeInTheDocument()
    expect(section.queryByRole('alert')).not.toBeInTheDocument()
    const urls = fetchMock.mock.calls.map(([input]) => String(input))
    expect(urls.filter((url) => url === '/api/companies/1')).toHaveLength(1)
    expect(urls.filter((url) => url === '/api/companies/1/job-positions')).toHaveLength(2)
  })

  it('相関図はサーバーでは描かず（ssr: false）、読み込みの途中は「相関図を読み込み中...」を出す', async () => {
    mockFetch({ status: 200, body: FULL })
    render(<PageContent />)

    const panel = await screen.findByRole('tabpanel')
    expect(within(panel).getByText('相関図を読み込み中...')).toBeInTheDocument()
    expect(dynamicStore.__companyDiagramDynamic?.ssr).toBe(false)
  })
})

/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen } from '@testing-library/react'
import PageContent from '@/app/admin/companies/[id]/edit/page-content'

// SOCAIAGENT-928: 技術情報の編集画面で、403/500 の応答を企業データとして読み込まない。
// 以前は応答の {error} を企業データとして入れ、入力欄が空になったまま保存で上書きできた。
// 取得後の読み直しが失敗した場合も、理由を出して保存を押せないようにする。

jest.mock('next/navigation', () => ({ useParams: () => ({ id: '7' }) }))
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
  })

  it.each([
    [403, { error: 'forbidden' }, 'この企業情報を見る権限がありません。'],
    [500, { error: 'DBに接続できませんでした' }, 'DBに接続できませんでした'],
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

    expect(await screen.findByText(message)).toBeInTheDocument()
    // 読み込めていた内容は、エラーの応答で空にしない
    expect(screen.getByText('Go')).toBeInTheDocument()
    const saveButtons = screen.getAllByRole('button', { name: '保存' })
    expect(saveButtons.length).toBeGreaterThan(0)
    for (const b of saveButtons) expect(b).toBeDisabled()
  })
})

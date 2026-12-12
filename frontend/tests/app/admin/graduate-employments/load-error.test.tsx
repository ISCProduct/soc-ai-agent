/**
 * @jest-environment jsdom
 */
/**
 * 卒業生の就職実績 登録・編集画面の読み込み失敗（SOCAIAGENT-927）。
 * 読み込みに失敗したとき、空の選択肢・空のフォームのまま保存できてしまわないことを確かめる。
 */
import { render, screen } from '@testing-library/react'
import NewPageContent from '@/app/admin/graduate-employments/new/page-content'
import EditPageContent from '@/app/admin/graduate-employments/[id]/edit/page-content'

jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: jest.fn() }),
  useParams: () => ({ id: '5' }),
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
    getAdminFetchHeaders: () => ({}),
  },
}))

jest.mock('@/lib/admin/school-access', () => ({
  getAdminSchoolAccess: async () => ({ restricted: false, schools: [] }),
}))

const originalFetch = global.fetch

function res(body: unknown, status = 200) {
  const raw = body === undefined ? '' : JSON.stringify(body)
  return { ok: status >= 200 && status < 300, status, text: async () => raw, json: async () => body }
}

function mockFetch(handler: (url: string) => unknown) {
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL) => handler(String(input))) as unknown as typeof fetch
}

describe('卒業生の就職実績 読み込み失敗', () => {
  afterEach(() => {
    global.fetch = originalFetch
  })

  it('編集: 登録内容が 403 で読めないと理由を出し、フォームと更新ボタンを出さない', async () => {
    mockFetch((url) => {
      if (url === '/api/admin/graduate-employments/5') return res(undefined, 403)
      if (url.startsWith('/api/admin/job-positions')) return res({ positions: [] })
      return res([{ id: 1, name: 'A社' }])
    })
    render(<EditPageContent />)
    expect(await screen.findByText(/権限がありません/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '更新する' })).not.toBeInTheDocument()
    expect(screen.queryByLabelText('卒業生氏名')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: '再読み込み' })).toBeInTheDocument()
  })

  it('登録: 企業名の取得に失敗すると理由を出し、登録ボタンを押せない', async () => {
    mockFetch((url) => {
      if (url === '/api/admin/companies/names') return res({ error: '企業名を取得できません' }, 500)
      return res({ positions: [] })
    })
    render(<NewPageContent />)
    expect(await screen.findByText('企業名を取得できません')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '登録する' })).toBeDisabled()
  })
})

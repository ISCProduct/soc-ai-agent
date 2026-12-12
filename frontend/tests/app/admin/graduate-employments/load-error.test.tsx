/**
 * @jest-environment jsdom
 */
/**
 * 卒業生の就職実績 登録・編集画面の読み込み失敗（SOCAIAGENT-927）。
 * 読み込みに失敗したとき、空の選択肢・空のフォームのまま保存できてしまわないことを確かめる。
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import NewPageContent from '@/app/admin/graduate-employments/new/page-content'
import EditPageContent from '@/app/admin/graduate-employments/[id]/edit/page-content'

const mockPush = jest.fn()

jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: mockPush }),
  useParams: () => ({ id: '5' }),
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
    getAdminFetchHeaders: () => ({}),
  },
}))

const mockGetAdminSchoolAccess = jest.fn()

jest.mock('@/lib/admin/school-access', () => ({
  getAdminSchoolAccess: () => mockGetAdminSchoolAccess(),
}))

/** システム管理者（担当校の制限なし） */
const UNRESTRICTED_ACCESS = { restricted: false, schools: [] }

const originalFetch = global.fetch

function res(body: unknown, status = 200) {
  const raw = body === undefined ? '' : JSON.stringify(body)
  return { ok: status >= 200 && status < 300, status, text: async () => raw, json: async () => body }
}

type Handler = (url: string, init?: RequestInit) => unknown

function mockFetch(handler: Handler) {
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => handler(String(input), init)) as unknown as typeof fetch
}

const entry = {
  id: 5,
  company_id: 1,
  job_position_id: null,
  graduate_name: '山田 花子',
  graduation_year: 2025,
  school_name: 'テスト専門学校',
  department: '情報処理科',
  hired_at: '2025-04-01T00:00:00Z',
  note: '',
}

/** 編集画面の読み込みは成功させ、保存（PUT）だけ差し替える */
function mockEditFetch(onPut: Handler) {
  mockFetch((url, init) => {
    if (init?.method === 'PUT') return onPut(url, init)
    if (url === '/api/admin/graduate-employments/5') return res(entry)
    if (url.startsWith('/api/admin/job-positions')) return res({ positions: [] })
    return res([{ id: 1, name: 'A社' }])
  })
}

describe('卒業生の就職実績 読み込み失敗', () => {
  beforeEach(() => {
    mockGetAdminSchoolAccess.mockResolvedValue(UNRESTRICTED_ACCESS)
  })

  afterEach(() => {
    global.fetch = originalFetch
    mockPush.mockReset()
    jest.useRealTimers()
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

  it('編集: 200 でも本文が空なら読み込み失敗を出し、フォームを出さない', async () => {
    mockFetch((url) => {
      if (url === '/api/admin/graduate-employments/5') return res(undefined, 200)
      if (url.startsWith('/api/admin/job-positions')) return res({ positions: [] })
      return res([{ id: 1, name: 'A社' }])
    })
    render(<EditPageContent />)
    expect(await screen.findByText('就職情報を読み込めませんでした')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '更新する' })).not.toBeInTheDocument()
    expect(screen.queryByLabelText('卒業生氏名')).not.toBeInTheDocument()
  })

  it('編集: 読み込みに成功するとフォームに値が入り、更新すると一覧へ戻る', async () => {
    const onPut = jest.fn(() => res({ ...entry }))
    mockEditFetch(onPut)
    render(<EditPageContent />)
    expect(await screen.findByDisplayValue('山田 花子')).toBeInTheDocument()
    expect(screen.getByDisplayValue('2025-04-01')).toBeInTheDocument()
    const button = screen.getByRole('button', { name: '更新する' })
    expect(button).toBeEnabled()

    fireEvent.click(button)
    await waitFor(() => expect(mockPush).toHaveBeenCalledWith('/admin/graduate-employments'))
    expect(onPut).toHaveBeenCalledWith('/api/admin/graduate-employments/5', expect.objectContaining({ method: 'PUT' }))
  })

  it('編集: 保存が 403 のときも読み込みと同じ権限不足の文言を出し、一覧へ戻らない', async () => {
    mockEditFetch(() => res({ error: 'forbidden' }, 403))
    render(<EditPageContent />)
    fireEvent.click(await screen.findByRole('button', { name: '更新する' }))
    expect(await screen.findByText(/権限がありません/)).toBeInTheDocument()
    expect(screen.queryByText('forbidden')).not.toBeInTheDocument()
    expect(mockPush).not.toHaveBeenCalled()
  })

  it('編集: 保存は一覧用の15秒では打ち切らない（60秒で打ち切る）', async () => {
    // 中断されるまで応答しない PUT
    mockEditFetch((_url, init) => new Promise((_resolve, reject) => {
      init?.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')))
    }))
    render(<EditPageContent />)
    const button = await screen.findByRole('button', { name: '更新する' })

    jest.useFakeTimers()
    fireEvent.click(button)
    await act(async () => { await jest.advanceTimersByTimeAsync(15_001) })
    expect(screen.queryByText(/タイムアウト/)).not.toBeInTheDocument()

    await act(async () => { await jest.advanceTimersByTimeAsync(45_000) })
    expect(screen.getByText(/タイムアウト/)).toBeInTheDocument()
  })

  it('登録: 読み込み中は「選択肢を読み込み中」を出し、登録ボタンを押せない', async () => {
    global.fetch = jest.fn().mockImplementation(() => new Promise(() => {})) as unknown as typeof fetch
    render(<NewPageContent />)
    expect(screen.getByText('選択肢を読み込み中…')).toBeInTheDocument()
    expect(screen.getByRole('progressbar')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '登録する' })).toBeDisabled()
  })

  it('登録: 職種の取得だけ失敗すると、企業を選んでも理由を出したまま登録ボタンを押せない', async () => {
    mockFetch((url) => {
      if (url.startsWith('/api/admin/job-positions')) return res(undefined, 500)
      return res([{ id: 1, name: 'A社' }])
    })
    render(<NewPageContent />)
    expect(await screen.findByText('職種を読み込めませんでした')).toBeInTheDocument()

    // 企業を選ぶ（!companyId で無効になっているだけではないことを確かめるため）
    fireEvent.mouseDown(screen.getByRole('combobox', { name: /企業/ }))
    fireEvent.click(within(screen.getByRole('listbox')).getByRole('option', { name: 'A社' }))
    await waitFor(() => expect(screen.getByRole('combobox', { name: /企業/ })).toHaveTextContent('A社'))

    expect(screen.getByText('職種を読み込めませんでした')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '登録する' })).toBeDisabled()
  })

  it('登録: 担当校の制限がある職員で担当校が0件なら、開いた時点で理由を出し、フォームと登録ボタンを出さない', async () => {
    mockGetAdminSchoolAccess.mockResolvedValue({ restricted: true, schools: [] })
    mockFetch((url) => {
      if (url.startsWith('/api/admin/job-positions')) return res({ positions: [] })
      return res([{ id: 1, name: 'A社' }])
    })
    render(<NewPageContent />)
    expect(
      await screen.findByText('担当校が設定されていないため登録できません。管理者に担当校の設定を依頼してください。'),
    ).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '登録する' })).not.toBeInTheDocument()
    expect(screen.queryByLabelText('卒業生氏名')).not.toBeInTheDocument()
  })

  it('登録: 担当校が1校ある職員にはフォームを出す', async () => {
    mockGetAdminSchoolAccess.mockResolvedValue({
      restricted: true,
      schools: [{ id: 3, organization_id: 1, name: 'テスト専門学校', status: 'active' }],
    })
    mockFetch((url) => {
      if (url.startsWith('/api/admin/job-positions')) return res({ positions: [] })
      return res([{ id: 1, name: 'A社' }])
    })
    render(<NewPageContent />)
    expect(await screen.findByRole('button', { name: '登録する' })).toBeInTheDocument()
    expect(screen.queryByText(/担当校が設定されていない/)).not.toBeInTheDocument()
  })

  it('登録: 保存が英語の 400（school_id is required）なら日本語の理由を出し、英語を出さない', async () => {
    mockFetch((url, init) => {
      if (init?.method === 'POST') return res({ error: 'school_id is required' }, 400)
      if (url.startsWith('/api/admin/job-positions')) return res({ positions: [] })
      return res([{ id: 1, name: 'A社' }])
    })
    render(<NewPageContent />)
    await waitFor(() => expect(screen.queryByText('選択肢を読み込み中…')).not.toBeInTheDocument())
    fireEvent.mouseDown(screen.getByRole('combobox', { name: /企業/ }))
    fireEvent.click(within(screen.getByRole('listbox')).getByRole('option', { name: 'A社' }))
    fireEvent.click(await screen.findByRole('button', { name: '登録する' }))

    expect(await screen.findByText(/入力内容に不足があるため保存できませんでした/)).toBeInTheDocument()
    expect(screen.queryByText('school_id is required')).not.toBeInTheDocument()
    expect(mockPush).not.toHaveBeenCalled()
  })
})

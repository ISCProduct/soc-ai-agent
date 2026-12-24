/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import ApplicationsPage from '@/app/applications/page-content'

jest.mock('next/navigation', () => {
  const router = { push: jest.fn(), replace: jest.fn(), back: jest.fn() }
  return {
    useRouter: () => router,
    useSearchParams: () => new URLSearchParams(),
    usePathname: () => '/applications',
  }
})

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, is_guest: false }),
    getUserFetchHeaders: () => ({}),
  },
}))

const originalFetch = global.fetch
afterEach(() => {
  global.fetch = originalFetch
})

function app(status: string) {
  return {
    id: 7,
    company_id: 10,
    company_name: '株式会社サンプル',
    company_industry: 'IT',
    match_id: 1,
    status,
    notes: '',
    applied_at: null,
    status_updated_at: null,
  }
}

function mockFetch(status: string) {
  const fetchMock = jest.fn(async (url: string, init?: RequestInit) => ({
    ok: true,
    status: 200,
    json: async () =>
      init?.method === 'PUT' ? {} : url === '/api/bff/resume-shares' ? [] : { applications: [app(status)], total: 1 },
  }))
  global.fetch = fetchMock as unknown as typeof fetch
  return fetchMock
}

const putCalls = (m: jest.Mock) => m.mock.calls.filter(([, init]) => init?.method === 'PUT')

async function openEdit(name = '内定を承諾する') {
  // 一覧の入口ボタン（nextActionLabel）。内定は複数選択肢のため「辞退・内定承諾を選ぶ」系の名前
  const entry = await screen.findByRole('button', { name: /を選ぶ$|する$/ })
  fireEvent.click(entry)
  return name
}

function selectStatus(label: string) {
  fireEvent.mouseDown(screen.getByRole('combobox', { name: '応募状況' }))
  fireEvent.click(within(screen.getByRole('listbox')).getByRole('option', { name: label }))
}

describe('辞退・内定承諾の確定（SOCAIAGENT-1009）', () => {
  it('内定の応募で変更を開くと未選択で、確定ボタンは押せない', async () => {
    mockFetch('offered')
    render(<ApplicationsPage />)
    await openEdit()
    expect(screen.getByRole('combobox', { name: '応募状況' })).toBeInTheDocument()
    expect(screen.queryByText('選考ステータス')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: '確定する' })).toBeDisabled()
  })

  it('選んだ内容がボタン名になる（辞退を確定する／内定を承諾する）', async () => {
    mockFetch('offered')
    render(<ApplicationsPage />)
    await openEdit()
    selectStatus('辞退')
    expect(screen.getByRole('button', { name: '辞退を確定する' })).toBeEnabled()
    selectStatus('内定承諾')
    expect(screen.getByRole('button', { name: '内定を承諾する' })).toBeEnabled()
  })

  it('辞退は元に戻せない旨の確認を確定するまで送信されず、成功すると「応募状況を更新しました」', async () => {
    const fetchMock = mockFetch('offered')
    render(<ApplicationsPage />)
    await openEdit()
    selectStatus('辞退')
    fireEvent.click(screen.getByRole('button', { name: '辞退を確定する' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('元に戻せません')
    expect(putCalls(fetchMock)).toHaveLength(0)
    fireEvent.click(within(dialog).getByRole('button', { name: '辞退を確定する' }))
    await waitFor(() => expect(putCalls(fetchMock)).toHaveLength(1))
    expect(JSON.parse(putCalls(fetchMock)[0][1].body)).toEqual({ status: 'withdrawn' })
    expect(await screen.findByText('応募状況を更新しました')).toBeInTheDocument()
  })

  it('確認で取り消すと送信しない', async () => {
    const fetchMock = mockFetch('offered')
    render(<ApplicationsPage />)
    await openEdit()
    selectStatus('内定承諾')
    fireEvent.click(screen.getByRole('button', { name: '内定を承諾する' }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: 'やめる' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(putCalls(fetchMock)).toHaveLength(0)
  })

  it('確定ボタンを連打しても送信は1回', async () => {
    const fetchMock = mockFetch('offered')
    render(<ApplicationsPage />)
    await openEdit()
    selectStatus('辞退')
    fireEvent.click(screen.getByRole('button', { name: '辞退を確定する' }))
    const dialog = await screen.findByRole('dialog')
    const btn = within(dialog).getByRole('button', { name: '辞退を確定する' })
    fireEvent.click(btn)
    fireEvent.click(btn)
    await waitFor(() => expect(putCalls(fetchMock)).toHaveLength(1))
  })

  it('失敗したときは確認ダイアログ内に理由を出し、閉じない', async () => {
    const fetchMock = jest.fn(async (url: string, init?: RequestInit) => ({
      ok: init?.method !== 'PUT',
      status: init?.method === 'PUT' ? 500 : 200,
      json: async () =>
        init?.method === 'PUT' ? { error: '更新に失敗しました' } : url === '/api/bff/resume-shares' ? [] : { applications: [app('offered')], total: 1 },
    }))
    global.fetch = fetchMock as unknown as typeof fetch
    render(<ApplicationsPage />)
    await openEdit()
    selectStatus('辞退')
    fireEvent.click(screen.getByRole('button', { name: '辞退を確定する' }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: '辞退を確定する' }))
    expect(await within(dialog).findByText('更新に失敗しました')).toBeInTheDocument()
    expect(screen.getByRole('dialog')).toBeInTheDocument()
  })
})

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

describe('辞退・内定承諾の確定（SOCAIAGENT-1009）', () => {
  it('内定のとき、選択式ではなく具体的なボタンが2つ出る', async () => {
    mockFetch('offered')
    render(<ApplicationsPage />)
    expect(await screen.findByRole('button', { name: '内定を承諾する' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '辞退する' })).toBeInTheDocument()
    expect(screen.queryByText('選考ステータス')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '保存' })).not.toBeInTheDocument()
  })

  it('辞退は確認ダイアログで確定するまで送信されない', async () => {
    const fetchMock = mockFetch('applied')
    render(<ApplicationsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '辞退する' }))
    const dialog = await screen.findByRole('dialog', { name: '株式会社サンプルへの応募を辞退しますか' })
    expect(dialog).toHaveTextContent('自分では元に戻せません')
    expect(putCalls(fetchMock)).toHaveLength(0)

    fireEvent.click(within(dialog).getByRole('button', { name: '辞退を確定する' }))
    await waitFor(() => expect(putCalls(fetchMock)).toHaveLength(1))
    expect(putCalls(fetchMock)[0][0]).toBe('/api/applications/7')
    expect(JSON.parse(putCalls(fetchMock)[0][1].body)).toEqual({ status: 'withdrawn' })
    expect(await screen.findByText('株式会社サンプルへの辞退を記録しました')).toBeInTheDocument()
    expect(screen.queryByText('ステータスを更新しました')).not.toBeInTheDocument()
  })

  it('確認で「やめる」を押すと送信せず、状態も変わらない', async () => {
    const fetchMock = mockFetch('offered')
    render(<ApplicationsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '内定を承諾する' }))
    const dialog = await screen.findByRole('dialog', { name: '株式会社サンプルの内定を承諾しますか' })
    fireEvent.click(within(dialog).getByRole('button', { name: 'やめる' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(putCalls(fetchMock)).toHaveLength(0)
    expect(screen.getByRole('button', { name: '内定を承諾する' })).toBeInTheDocument()
  })

  it('内定承諾を確定すると承諾の通知が出る', async () => {
    const fetchMock = mockFetch('offered')
    render(<ApplicationsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '内定を承諾する' }))
    const dialog = await screen.findByRole('dialog', { name: '株式会社サンプルの内定を承諾しますか' })
    fireEvent.click(within(dialog).getByRole('button', { name: '内定承諾を確定する' }))
    await waitFor(() => expect(putCalls(fetchMock)).toHaveLength(1))
    expect(JSON.parse(putCalls(fetchMock)[0][1].body)).toEqual({ status: 'accepted' })
    expect(await screen.findByText('株式会社サンプルの内定承諾を記録しました')).toBeInTheDocument()
  })
})

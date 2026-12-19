/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/score-validation/page-content'

// SOCAIAGENT-794: バリアント作成は、割合が空・範囲外なら送らず、失敗理由はダイアログ内に出す。

jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace: jest.fn() }),
}))

jest.mock('@/lib/admin/use-require-platform-admin', () => ({
  useRequirePlatformAdmin: () => true,
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
  },
}))

type Reply = { status: number; body?: unknown; jsonThrows?: boolean }
type Route = Reply | ((init?: RequestInit) => Reply)
const originalFetch = global.fetch

const RATIO_ERROR = '0 より大きく 1 以下の数を入れてください'
const FIXED_ERROR = '作成に失敗しました'
const NETWORK_ERROR = '作成に失敗しました。通信状況を確認して、もう一度お試しください'

function mockFetch(routes: Record<string, Route>) {
  const fetchMock = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    const method = (init?.method || 'GET').toUpperCase()
    const route = routes[`${method} ${url}`]
    if (!route) throw new Error(`想定外の呼び出し: ${method} ${url}`)
    const reply = typeof route === 'function' ? route(init) : route
    return {
      ok: reply.status >= 200 && reply.status < 300,
      status: reply.status,
      json: async () => {
        if (reply.jsonThrows) throw new Error('not json')
        return reply.body
      },
    }
  })
  global.fetch = fetchMock as unknown as typeof fetch
  return fetchMock
}

const listRoutes = {
  'GET /api/admin/score-validation/correlation': {
    status: 200,
    body: { rows: [], top_correlated: [], low_correlated: [], total_samples: 0 },
  },
  'GET /api/admin/score-validation/variants': { status: 200, body: { experiments: [] } },
}

function postCalls(fetchMock: jest.Mock) {
  return fetchMock.mock.calls.filter((call) => {
    const init = call[1] as RequestInit | undefined
    return String(call[0]) === '/api/admin/score-validation/variants' && (init?.method || 'GET').toUpperCase() === 'POST'
  })
}

async function openCreateDialog() {
  fireEvent.click(await screen.findByRole('tab', { name: 'A/Bテスト管理' }))
  fireEvent.click(await screen.findByRole('button', { name: 'バリアント作成' }))
  const dialog = await screen.findByRole('dialog')
  fireEvent.change(within(dialog).getByLabelText(/実験名/), { target: { value: 'exp-b' } })
  fireEvent.change(within(dialog).getByLabelText(/バリアント名/), { target: { value: 'treatment' } })
  return dialog
}

describe('バリアント作成の割合とエラー（SOCAIAGENT-794）', () => {
  afterEach(() => {
    global.fetch = originalFetch
  })

  it('比率が空だと送信されない', async () => {
    const fetchMock = mockFetch({
      ...listRoutes,
      'POST /api/admin/score-validation/variants': { status: 201, body: {} },
    })
    render(<PageContent />)
    const dialog = await openCreateDialog()
    fireEvent.change(within(dialog).getByLabelText(/トラフィック比率/), { target: { value: '' } })
    fireEvent.click(within(dialog).getByRole('button', { name: '作成' }))

    expect(await within(dialog).findByText(RATIO_ERROR)).toBeInTheDocument()
    expect(postCalls(fetchMock)).toHaveLength(0)
    expect(screen.getByRole('dialog')).toBeInTheDocument()
  })

  it('比率 1.5 だと送信されない', async () => {
    const fetchMock = mockFetch({
      ...listRoutes,
      'POST /api/admin/score-validation/variants': { status: 201, body: {} },
    })
    render(<PageContent />)
    const dialog = await openCreateDialog()
    fireEvent.change(within(dialog).getByLabelText(/トラフィック比率/), { target: { value: '1.5' } })
    fireEvent.click(within(dialog).getByRole('button', { name: '作成' }))

    expect(await within(dialog).findByText(RATIO_ERROR)).toBeInTheDocument()
    expect(postCalls(fetchMock)).toHaveLength(0)
  })

  it('BE の 400 本文をダイアログ内に出す', async () => {
    const message = 'experiment_name and variant_name are required'
    mockFetch({
      ...listRoutes,
      'POST /api/admin/score-validation/variants': { status: 400, body: { error: message } },
    })
    render(<PageContent />)
    const dialog = await openCreateDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: '作成' }))

    expect(await within(dialog).findByRole('alert')).toHaveTextContent(message)
    expect(screen.getAllByText(message)).toHaveLength(1)
    expect(dialog.contains(screen.getByText(message))).toBe(true)
  })

  it('本文が JSON でないときは固定文言', async () => {
    mockFetch({
      ...listRoutes,
      'POST /api/admin/score-validation/variants': { status: 500, jsonThrows: true },
    })
    render(<PageContent />)
    const dialog = await openCreateDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: '作成' }))

    expect(await within(dialog).findByText(FIXED_ERROR)).toBeInTheDocument()
  })

  it('通信に失敗したときは再試行を促す', async () => {
    const fetchMock = mockFetch(listRoutes)
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const method = (init?.method || 'GET').toUpperCase()
      if (method === 'POST') throw new Error('network')
      const url = String(input)
      const route = listRoutes[`GET ${url}` as keyof typeof listRoutes]
      if (!route) throw new Error(`想定外の呼び出し: GET ${url}`)
      return { ok: true, status: 200, json: async () => route.body }
    })
    render(<PageContent />)
    const dialog = await openCreateDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: '作成' }))

    expect(await within(dialog).findByText(NETWORK_ERROR)).toBeInTheDocument()
  })

  it('成功するとダイアログが閉じて一覧を取り直す', async () => {
    const fetchMock = mockFetch({
      ...listRoutes,
      'POST /api/admin/score-validation/variants': { status: 201, body: {} },
    })
    render(<PageContent />)
    const dialog = await openCreateDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: '作成' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    const gets = fetchMock.mock.calls.filter((call) => {
      const init = call[1] as RequestInit | undefined
      return String(call[0]) === '/api/admin/score-validation/variants' && (init?.method || 'GET').toUpperCase() === 'GET'
    })
    expect(gets).toHaveLength(2)
  })

  it('開き直すと前回のエラーが消えている', async () => {
    mockFetch({
      ...listRoutes,
      'POST /api/admin/score-validation/variants': { status: 201, body: {} },
    })
    render(<PageContent />)
    const dialog = await openCreateDialog()
    fireEvent.change(within(dialog).getByLabelText(/トラフィック比率/), { target: { value: '' } })
    fireEvent.click(within(dialog).getByRole('button', { name: '作成' }))
    expect(await within(dialog).findByText(RATIO_ERROR)).toBeInTheDocument()

    fireEvent.click(within(dialog).getByRole('button', { name: 'キャンセル' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    fireEvent.click(screen.getByRole('button', { name: 'バリアント作成' }))
    const reopened = await screen.findByRole('dialog')
    expect(within(reopened).queryByText(RATIO_ERROR)).not.toBeInTheDocument()
    expect(within(reopened).getByLabelText(/トラフィック比率/)).toHaveValue(0.5)
  })
})

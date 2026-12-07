/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/score-validation/page-content'

// SOCAIAGENT-785: バリアント作成の失敗は、開いているダイアログの中に出す。

jest.mock('@/lib/admin/use-require-platform-admin', () => ({
  useRequirePlatformAdmin: () => true,
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
  },
}))

type Reply = { status: number; body?: unknown }
const originalFetch = global.fetch

function mockFetch(routes: Record<string, Reply>) {
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    const method = (init?.method || 'GET').toUpperCase()
    const reply = routes[`${method} ${url}`]
    if (!reply) throw new Error(`想定外の呼び出し: ${method} ${url}`)
    return {
      ok: reply.status >= 200 && reply.status < 300,
      status: reply.status,
      json: async () => reply.body,
    }
  }) as unknown as typeof fetch
}

async function openCreateDialog() {
  fireEvent.click(await screen.findByRole('tab', { name: 'A/Bテスト管理' }))
  fireEvent.click(await screen.findByRole('button', { name: 'バリアント作成' }))
  const dialog = await screen.findByRole('dialog')
  fireEvent.change(within(dialog).getByLabelText(/実験名/), { target: { value: 'exp-b' } })
  fireEvent.change(within(dialog).getByLabelText(/バリアント名/), { target: { value: 'treatment' } })
  return dialog
}

describe('バリアント作成の失敗（SOCAIAGENT-785）', () => {
  afterEach(() => {
    global.fetch = originalFetch
  })

  it('バリアント作成の失敗がダイアログの中に出る', async () => {
    mockFetch({
      'GET /api/admin/score-validation/correlation': {
        status: 200,
        body: { rows: [], top_correlated: [], low_correlated: [], total_samples: 0 },
      },
      'GET /api/admin/score-validation/variants': { status: 200, body: { experiments: [] } },
      'POST /api/admin/score-validation/variants': { status: 500 },
    })
    render(<PageContent />)
    const dialog = await openCreateDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: '作成' }))

    expect(await within(dialog).findByText('作成に失敗しました')).toBeInTheDocument()
    expect(screen.getByRole('dialog')).toBeInTheDocument()
  })

  it('開き直すと前回のエラーが消える', async () => {
    mockFetch({
      'GET /api/admin/score-validation/correlation': {
        status: 200,
        body: { rows: [], top_correlated: [], low_correlated: [], total_samples: 0 },
      },
      'GET /api/admin/score-validation/variants': { status: 200, body: { experiments: [] } },
      'POST /api/admin/score-validation/variants': { status: 500 },
    })
    render(<PageContent />)
    const dialog = await openCreateDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: '作成' }))
    expect(await within(dialog).findByText('作成に失敗しました')).toBeInTheDocument()

    fireEvent.click(within(dialog).getByRole('button', { name: 'キャンセル' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: 'バリアント作成' }))
    const reopened = await screen.findByRole('dialog')
    expect(within(reopened).queryByText('作成に失敗しました')).not.toBeInTheDocument()
  })
})

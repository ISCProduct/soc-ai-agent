/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { AIBudgetSettings } from '@/components/admin/AIBudgetSettings'

// AI 利用上限の解除の確認は window.confirm ではなく MUI の Dialog（ConfirmDialog）で行う（SOCAIAGENT-731）

jest.mock('@/lib/auth', () => ({
  authService: {
    getAdminFetchHeaders: () => ({}),
  },
}))

const SETTING = {
  id: 1,
  scope: 'user',
  scope_id: 12,
  daily_limit_usd: 1,
  monthly_limit_usd: 10,
  daily_used_usd: 0.5,
  monthly_used_usd: 2,
}

const originalFetch = global.fetch

type DeleteResult = { ok: boolean; status: number; body: string } | Promise<never>

function mockFetch(onDelete: () => DeleteResult = () => ({ ok: true, status: 200, body: '{}' })) {
  let settings = [SETTING]
  const fetchMock = jest.fn().mockImplementation(async (_input: RequestInfo | URL, init?: RequestInit) => {
    const method = (init?.method || 'GET').toUpperCase()
    if (method === 'DELETE') {
      const result = await onDelete()
      if (result.ok) settings = []
      return { ok: result.ok, status: result.status, text: async () => result.body }
    }
    const body = JSON.stringify({ settings, total: settings.length, limit: 50, offset: 0 })
    return { ok: true, status: 200, text: async () => body }
  })
  global.fetch = fetchMock as unknown as typeof fetch
  return fetchMock
}

function deleteCalls(fetchMock: jest.Mock) {
  return fetchMock.mock.calls.filter((c) => (c[1]?.method || '').toUpperCase() === 'DELETE')
}

async function openDialog() {
  fireEvent.click(await screen.findByRole('button', { name: '解除' }))
  return screen.findByRole('dialog', { name: 'AI利用上限を解除' })
}

describe('AIBudgetSettings 上限の解除の確認ダイアログ', () => {
  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  it('解除を押すと確認ダイアログが出て、キャンセルに初期フォーカスがある。確定するまで DELETE を呼ばない', async () => {
    const confirmSpy = jest.spyOn(window, 'confirm')
    const fetchMock = mockFetch()
    render(<AIBudgetSettings />)

    const dialog = await openDialog()
    expect(dialog).toHaveTextContent('利用者ID 12 のAI利用上限（日次・月次）を解除します。')
    expect(within(dialog).getByRole('button', { name: 'キャンセル' })).toHaveFocus()
    expect(within(dialog).getByRole('button', { name: '解除する' })).toHaveClass('MuiButton-colorError')
    expect(deleteCalls(fetchMock)).toHaveLength(0)
    expect(confirmSpy).not.toHaveBeenCalled()
  })

  it('キャンセルでは解除しない', async () => {
    const fetchMock = mockFetch()
    render(<AIBudgetSettings />)

    const dialog = await openDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: 'キャンセル' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(deleteCalls(fetchMock)).toHaveLength(0)
  })

  it('Esc でも解除しない', async () => {
    const fetchMock = mockFetch()
    render(<AIBudgetSettings />)

    const dialog = await openDialog()
    fireEvent.keyDown(dialog, { key: 'Escape' })

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(deleteCalls(fetchMock)).toHaveLength(0)
  })

  it('背景のクリックでも解除しない', async () => {
    const fetchMock = mockFetch()
    render(<AIBudgetSettings />)

    await openDialog()
    // MUI の Dialog は、背景（Backdrop）のクリックを onClose('backdropClick') として扱う
    fireEvent.click(document.querySelector('.MuiBackdrop-root') as Element)

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(deleteCalls(fetchMock)).toHaveLength(0)
  })

  it('確定すると、解除の API を1回だけ呼び（続けて押しても1回）、結果を知らせてダイアログを閉じる', async () => {
    let resolveDelete: (value: DeleteResult) => void = () => {}
    const fetchMock = mockFetch(() => new Promise((resolve) => { resolveDelete = resolve }) as unknown as DeleteResult)
    render(<AIBudgetSettings />)

    const dialog = await openDialog()
    const confirm = within(dialog).getByRole('button', { name: '解除する' })
    fireEvent.click(confirm)
    fireEvent.click(confirm)

    await waitFor(() => expect(deleteCalls(fetchMock)).toHaveLength(1))
    expect(String(deleteCalls(fetchMock)[0][0])).toBe('/api/admin/ai-budgets?scope=user&scope_id=12')
    // 処理中は、どちらのボタンも押せない
    expect(within(dialog).getByRole('button', { name: 'キャンセル' })).toBeDisabled()
    expect(confirm).toBeDisabled()

    resolveDelete({ ok: true, status: 200, body: '{}' })

    expect(await screen.findByText('AI利用上限を解除しました')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(deleteCalls(fetchMock)).toHaveLength(1)
  })

  it('解除の API が失敗したら、画面で失敗を知らせる', async () => {
    mockFetch(() => ({ ok: false, status: 500, body: JSON.stringify({ error: '解除に失敗しました（テスト）' }) }))
    render(<AIBudgetSettings />)

    const dialog = await openDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: '解除する' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('解除に失敗しました（テスト）')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    // 解除されていないので、行は残る
    expect(screen.getByRole('button', { name: '解除' })).toBeInTheDocument()
  })
})

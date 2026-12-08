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

const SCHOOL_SETTING = { ...SETTING, id: 2, scope: 'school', scope_id: 3 }

const originalFetch = global.fetch

type DeleteResult = { ok: boolean; status: number; body: string }

function mockFetch(
  onDelete: () => DeleteResult | Promise<DeleteResult> = () => ({ ok: true, status: 200, body: '{}' }),
  initialSettings: (typeof SETTING)[] = [SETTING],
) {
  let settings = initialSettings
  const fetchMock = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const method = (init?.method || 'GET').toUpperCase()
    if (method === 'DELETE') {
      const result = await onDelete()
      if (result.ok) {
        const params = new URL(String(input), 'http://localhost').searchParams
        settings = settings.filter(
          (s) => !(s.scope === params.get('scope') && String(s.scope_id) === params.get('scope_id')),
        )
      }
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

async function openDialog(rowIndex = 0) {
  await screen.findAllByRole('button', { name: '解除' })
  fireEvent.click(screen.getAllByRole('button', { name: '解除' })[rowIndex])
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
    const fetchMock = mockFetch(() => new Promise<DeleteResult>((resolve) => { resolveDelete = resolve }))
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

    // 結果のメッセージは MUI の Alert（role="status"）。フォーカスは文字ではなく、その外枠に移る（SOCAIAGENT-532）
    const status = (await screen.findByText('AI利用上限を解除しました')).closest('[role="status"]')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(deleteCalls(fetchMock)).toHaveLength(1)
    // 一覧を取り直して行が消え、フォーカスは消えた行ではなく結果のメッセージへ移る
    await waitFor(() => expect(screen.queryByRole('button', { name: '解除' })).not.toBeInTheDocument())
    await waitFor(() => expect(status).toHaveFocus())
  })

  it('一覧の取り直しを待たずに、解除の API が終わった時点でダイアログを閉じる', async () => {
    let listCalls = 0
    let resolveRefetch: () => void = () => {}
    const fetchMock = mockFetch()
    const base = fetchMock.getMockImplementation()!
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      if ((init?.method || 'GET').toUpperCase() === 'GET' && ++listCalls === 2) {
        await new Promise<void>((resolve) => { resolveRefetch = resolve })
      }
      return base(input, init)
    })
    render(<AIBudgetSettings />)

    const dialog = await openDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: '解除する' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(listCalls).toBe(2)
    resolveRefetch()
    await waitFor(() => expect(screen.queryByRole('button', { name: '解除' })).not.toBeInTheDocument())
  })

  it('複数の行があるとき、押した行（学校）だけを対象にする', async () => {
    const fetchMock = mockFetch(undefined, [SETTING, SCHOOL_SETTING])
    render(<AIBudgetSettings />)

    const dialog = await openDialog(1)
    expect(dialog).toHaveTextContent('学校ID 3 のAI利用上限（日次・月次）を解除します。')
    fireEvent.click(within(dialog).getByRole('button', { name: '解除する' }))

    await waitFor(() => expect(deleteCalls(fetchMock)).toHaveLength(1))
    expect(String(deleteCalls(fetchMock)[0][0])).toBe('/api/admin/ai-budgets?scope=school&scope_id=3')
    // 利用者の行は残る
    await waitFor(() => expect(screen.getAllByRole('button', { name: '解除' })).toHaveLength(1))
  })

  it('解除の API が失敗したら、どの対象かを添えて画面で失敗を知らせる', async () => {
    mockFetch(() => ({ ok: false, status: 404, body: JSON.stringify({ error: '解除に失敗しました（テスト）' }) }))
    render(<AIBudgetSettings />)

    const dialog = await openDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: '解除する' }))

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('利用者ID 12：解除に失敗しました（テスト）')
    // 次にすることを添える（SOCAIAGENT-841）
    expect(alert).toHaveTextContent('時間をおいて、もう一度解除してください。')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    // 解除されていないので、行は残る
    expect(screen.getByRole('button', { name: '解除' })).toBeInTheDocument()
    // メッセージはカードの一番上に出るので、フォーカスをそこへ移して見える位置へ動かす（SOCAIAGENT-841）
    await waitFor(() => expect(alert).toHaveFocus())
  })

  it('解除の API が 500 でも、対象と次にすることを添えて知らせ、フォーカスをエラーへ移す', async () => {
    mockFetch(() => ({ ok: false, status: 500, body: JSON.stringify({ error: 'internal server error' }) }))
    render(<AIBudgetSettings />)

    const dialog = await openDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: '解除する' }))

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('利用者ID 12：internal server error 時間をおいて、もう一度解除してください。')
    await waitFor(() => expect(alert).toHaveFocus())
  })

  it('ほかの管理者が先に解除していても（API は 204）、成功として一覧を読み直し、行が消える', async () => {
    // バックエンドの解除は、無い設定を消しても 204 を返す（DeleteSetting は消した件数を見ない）。
    // 一覧の取り直しでは、もう返ってこない（SOCAIAGENT-841）
    const fetchMock = mockFetch(() => ({ ok: true, status: 204, body: '' }))
    render(<AIBudgetSettings />)

    const dialog = await openDialog()
    fireEvent.click(within(dialog).getByRole('button', { name: '解除する' }))

    expect(await screen.findByText('AI利用上限を解除しました')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByRole('button', { name: '解除' })).not.toBeInTheDocument())
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(fetchMock.mock.calls.filter((c) => (c[1]?.method || 'GET').toUpperCase() === 'GET')).toHaveLength(2)
  })

  it('読み直しの途中で別の行の解除を開いてキャンセルすると、フォーカスは前回のメッセージではなく「解除」ボタンに残る', async () => {
    let listCalls = 0
    let resolveRefetch: () => void = () => {}
    const fetchMock = mockFetch(undefined, [SETTING, SCHOOL_SETTING])
    const base = fetchMock.getMockImplementation()!
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      if ((init?.method || 'GET').toUpperCase() === 'GET' && ++listCalls === 2) {
        await new Promise<void>((resolve) => { resolveRefetch = resolve })
      }
      return base(input, init)
    })
    render(<AIBudgetSettings />)

    // 利用者の行を解除する。一覧の読み直しは止めておく
    const first = await openDialog(0)
    fireEvent.click(within(first).getByRole('button', { name: '解除する' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(listCalls).toBe(2)

    // 読み直しの途中で、学校の行の解除を開いてキャンセルする
    const schoolButton = screen.getAllByRole('button', { name: '解除' })[1]
    schoolButton.focus()
    fireEvent.click(schoolButton)
    const second = await screen.findByRole('dialog', { name: 'AI利用上限を解除' })
    fireEvent.click(within(second).getByRole('button', { name: 'キャンセル' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    // 読み直しが終わっても、フォーカスは学校の行の「解除」ボタンのまま
    resolveRefetch()
    await waitFor(() => expect(screen.getAllByRole('button', { name: '解除' })).toHaveLength(1))
    await waitFor(() => expect(screen.queryByText('設定を読み込んでいます...')).not.toBeInTheDocument())
    expect(screen.getByRole('button', { name: '解除' })).toHaveFocus()
  })
})

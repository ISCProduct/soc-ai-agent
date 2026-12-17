/**
 * @jest-environment jsdom
 */
import { act, render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/applications/page-content'
import { STATUS_LABELS, adminNextStatuses } from '@/lib/application-status'

jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace: jest.fn() }),
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
    getAdminFetchHeaders: () => ({}),
  },
}))

// 学校絞り込みUIは担当校なしで固定し、初回ロードを即解決させる
jest.mock('@/lib/admin/school-access', () => ({
  getAdminSchoolAccess: async () => ({ restricted: false, schools: [] }),
}))

const TOTAL = 51
const originalFetch = global.fetch

/**
 * 応募51件（すべて applied）を持つ一覧 API のモック。status で絞り込み、offset から1ページ分（最大50件）を返す。
 * PATCH でステータスを書き替えると以降の一覧に反映される。
 */
function mockPagedList() {
  const store = Array.from({ length: TOTAL }, (_, i) => ({
    id: i + 1,
    user_id: 100 + i,
    company_id: 1,
    company_name: `テスト企業${i + 1}`,
    status: 'applied',
    notes: '',
  }))
  const fetchMock = jest.fn().mockImplementation((input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://localhost')
    if ((init?.method || 'GET').toUpperCase() === 'PATCH') {
      const id = Number(url.pathname.split('/').at(-2))
      const target = store.find((a) => a.id === id)
      if (target) target.status = JSON.parse(String(init?.body)).status
      return Promise.resolve({ ok: true, status: 200, json: async () => target })
    }
    const status = url.searchParams.get('status')
    const offset = Number(url.searchParams.get('offset') ?? 0)
    const limit = Number(url.searchParams.get('limit') ?? 50)
    const matched = store.filter((a) => !status || a.status === status)
    const applications = matched.slice(offset, offset + limit).map((a) => ({ ...a }))
    return Promise.resolve({ ok: true, status: 200, json: async () => ({ applications, total: matched.length }) })
  })
  global.fetch = fetchMock
  return fetchMock
}

/** 一覧上部のステータス絞り込みを切り替える */
function selectStatusFilter(label: string) {
  fireEvent.mouseDown(screen.getByRole('combobox', { name: 'ステータス' }))
  fireEvent.click(within(screen.getByRole('listbox')).getByRole('option', { name: label }))
}

const listCalls = (fetchMock: jest.Mock) =>
  fetchMock.mock.calls
    .map(([input]) => new URL(String(input), 'http://localhost'))
    .filter((u) => u.pathname === '/api/admin/applications')

describe('管理画面の応募一覧 ページ送り (SOCAIAGENT-739)', () => {
  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  // 51件の表は、全体実行の負荷で既定の 5 秒を超える
  it('51件目は次のページで offset=50 を送って取得できる', async () => {
    const fetchMock = mockPagedList()
    render(<PageContent />)

    expect(await screen.findByText('テスト企業1')).toBeInTheDocument()
    expect(screen.queryByText('テスト企業51')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '次のページ' }))

    expect(await screen.findByText('テスト企業51')).toBeInTheDocument()
    const last = listCalls(fetchMock).at(-1)
    expect(last?.searchParams.get('offset')).toBe('50')
    expect(last?.searchParams.get('limit')).toBe('50')
  }, 30000)

  it('絞り込みを変えると offset を付けずに1ページ目から取り直す', async () => {
    const fetchMock = mockPagedList()
    render(<PageContent />)

    await screen.findByText('テスト企業1')
    fireEvent.click(screen.getByRole('button', { name: '次のページ' }))
    await screen.findByText('テスト企業51')

    selectStatusFilter('書類選考中')

    await waitFor(() => {
      const last = listCalls(fetchMock).at(-1)
      expect(last?.searchParams.get('status')).toBe('document_screening')
      expect(last?.searchParams.has('offset')).toBe(false)
    })
    expect(await screen.findByText('この条件に当てはまる応募はありません')).toBeInTheDocument()
  })

  it('絞り込み中に最終ページの行を更新しても、その行は残り一覧は取り直さない', async () => {
    const fetchMock = mockPagedList()
    render(<PageContent />)

    await screen.findByText('テスト企業1')
    selectStatusFilter(STATUS_LABELS.applied)
    await screen.findByText('テスト企業1')
    fireEvent.click(screen.getByRole('button', { name: '次のページ' }))

    const row = (await screen.findByText('テスト企業51')).closest('tr') as HTMLElement
    const getsBefore = listCalls(fetchMock).length
    fireEvent.mouseDown(within(row).getByRole('combobox'))
    const nextLabel = STATUS_LABELS[adminNextStatuses('applied')[0]]
    fireEvent.click(within(screen.getByRole('listbox')).getByRole('option', { name: nextLabel }))
    fireEvent.click(within(row).getByRole('button', { name: '更新' }))

    // 成功後はページを取り直さない。絞り込みから外れても行は残り、1ページ目には戻らない
    await waitFor(() => {
      const current = screen.getByText('テスト企業51').closest('tr') as HTMLElement
      expect(within(current).getByRole('button', { name: '更新' })).not.toBeDisabled()
    })
    expect(screen.getByText('テスト企業51')).toBeInTheDocument()
    expect(screen.queryByText('テスト企業1')).not.toBeInTheDocument()
    expect(listCalls(fetchMock)).toHaveLength(getsBefore)
    expect(screen.queryByRole('status', { name: '応募を読み込み中' })).not.toBeInTheDocument()
  })
})

type AppRow = {
  id: number
  user_id: number
  company_id: number
  company_name: string
  status: string
  notes: string
}

const TWO_APPS: AppRow[] = [
  { id: 1, user_id: 10, company_id: 1, company_name: 'A社', status: 'applied', notes: '' },
  { id: 2, user_id: 11, company_id: 2, company_name: 'B社', status: 'applied', notes: 'メモB' },
]

function jsonRes(body: unknown, ok = true, status = ok ? 200 : 500) {
  return { ok, status, json: async () => body }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

const isListGet = (call: unknown[]) => {
  const url = String(call[0])
  const init = call[1] as { method?: string } | undefined
  const method = (init?.method || 'GET').toUpperCase()
  return method === 'GET' && url.startsWith('/api/admin/applications') && !url.includes('/status')
}

const patchCalls = (fetchMock: jest.Mock) =>
  fetchMock.mock.calls.filter((call) => {
    const init = call[1] as { method?: string } | undefined
    return (init?.method || '').toUpperCase() === 'PATCH' && String(call[0]).includes('/status')
  })

function rowOf(company: string) {
  const row = screen.getByText(company).closest('tr')
  if (!row) throw new Error(`${company} の行がありません`)
  return row
}

async function chooseStatus(row: HTMLElement, label: string) {
  fireEvent.mouseDown(within(row).getByRole('combobox'))
  fireEvent.click(await screen.findByRole('option', { name: label }))
}

describe('管理画面の応募ステータス更新', () => {
  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  function mockApps(
    onPatch: (url: string) => unknown,
    applications: AppRow[] = [TWO_APPS[0]],
  ) {
    const fetchMock = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      const method = (init?.method || 'GET').toUpperCase()
      if (method === 'PATCH') return onPatch(url)
      if (url.startsWith('/api/admin/applications')) {
        return jsonRes({ applications, total: applications.length })
      }
      return jsonRes({})
    })
    global.fetch = fetchMock as unknown as typeof fetch
    return fetchMock
  }

  it('通信失敗でエラーを出し、更新を再び押せる', async () => {
    const fetchMock = mockApps(() => {
      throw new TypeError('Failed to fetch')
    })
    render(<PageContent />)
    await screen.findByText('A社')
    fireEvent.click(within(rowOf('A社')).getByRole('button', { name: '更新' }))
    expect(
      await screen.findByRole('alert'),
    ).toHaveTextContent('A社のステータスを更新できませんでした。通信状況を確認して、もう一度お試しください')
    await waitFor(() => {
      expect(within(rowOf('A社')).getByRole('button', { name: '更新' })).not.toBeDisabled()
    })
    expect(patchCalls(fetchMock)).toHaveLength(1)
  })

  it('HTTP 409 で BE の文言を出す', async () => {
    mockApps(() =>
      jsonRes({ error: 'invalid_status_transition: この遷移は許可されていません' }, false, 409),
    )
    render(<PageContent />)
    await screen.findByText('A社')
    fireEvent.click(within(rowOf('A社')).getByRole('button', { name: '更新' }))
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('A社のステータスを更新できませんでした')
    expect(alert).toHaveTextContent('invalid_status_transition: この遷移は許可されていません')
  })

  it('保存中は同じ行の更新が押せない', async () => {
    const gate = deferred<ReturnType<typeof jsonRes>>()
    const fetchMock = mockApps(() => gate.promise)
    render(<PageContent />)
    await screen.findByText('A社')
    fireEvent.click(within(rowOf('A社')).getByRole('button', { name: '更新' }))
    const button = await screen.findByRole('button', { name: '更新' })
    await waitFor(() => expect(button).toBeDisabled())
    expect(within(rowOf('A社')).getByRole('combobox')).toHaveAttribute('aria-disabled', 'true')
    expect(within(rowOf('A社')).getByRole('textbox', { name: '応募 1 のメモ' })).toBeDisabled()
    fireEvent.click(button)
    expect(patchCalls(fetchMock)).toHaveLength(1)
    await act(async () => {
      gate.resolve(jsonRes({ id: 1, status: 'applied', notes: '' }))
      await gate.promise
    })
    await waitFor(() => expect(screen.getByRole('button', { name: '更新' })).not.toBeDisabled())
  })

  it('保存中でもほかの行は押せる', async () => {
    const gate = deferred<ReturnType<typeof jsonRes>>()
    mockApps((url) => (url.includes('/1/status') ? gate.promise : jsonRes({ id: 2, status: 'applied', notes: 'メモB' })), TWO_APPS)
    render(<PageContent />)
    await screen.findByText('A社')
    fireEvent.click(within(rowOf('A社')).getByRole('button', { name: '更新' }))
    await waitFor(() => expect(within(rowOf('A社')).getByRole('button', { name: '更新' })).toBeDisabled())
    expect(within(rowOf('B社')).getByRole('button', { name: '更新' })).not.toBeDisabled()
    await act(async () => {
      gate.resolve(jsonRes({ id: 1, status: 'applied', notes: '' }))
      await gate.promise
    })
  })

  it('成功後は該当行だけ差し替え、再取得しない', async () => {
    const fetchMock = mockApps(
      () => jsonRes({ id: 1, status: 'document_screening', notes: 'サーバが付けたメモ' }),
      TWO_APPS,
    )
    render(<PageContent />)
    await screen.findByText('A社')
    const note = within(rowOf('B社')).getByDisplayValue('メモB')
    fireEvent.change(note, { target: { value: '残すメモ' } })
    await chooseStatus(rowOf('A社'), '書類選考中')
    const getsBefore = fetchMock.mock.calls.filter(isListGet).length
    fireEvent.click(within(rowOf('A社')).getByRole('button', { name: '更新' }))
    await waitFor(() => {
      expect(within(rowOf('A社')).getByRole('combobox')).toHaveTextContent('書類選考中')
      expect(within(rowOf('A社')).getByRole('textbox', { name: '応募 1 のメモ' })).toHaveValue('サーバが付けたメモ')
    })
    fireEvent.mouseDown(within(rowOf('A社')).getByRole('combobox'))
    expect(screen.queryByRole('option', { name: '応募済み' })).not.toBeInTheDocument()
    expect(within(rowOf('B社')).getByDisplayValue('残すメモ')).toBeInTheDocument()
    expect(screen.queryByRole('status', { name: '応募を読み込み中' })).not.toBeInTheDocument()
    expect(fetchMock.mock.calls.filter(isListGet)).toHaveLength(getsBefore)
  })

  it('保存開始前の一覧応答は、保存した行を元に戻さない', async () => {
    const initial = deferred<ReturnType<typeof jsonRes>>()
    const stale = deferred<ReturnType<typeof jsonRes>>()
    const later = deferred<ReturnType<typeof jsonRes>>()
    const patch = deferred<ReturnType<typeof jsonRes>>()
    let gets = 0
    const applied: AppRow = {
      id: 1,
      user_id: 10,
      company_id: 1,
      company_name: 'A社',
      status: 'applied',
      notes: '',
    }
    const fetchMock = jest.fn().mockImplementation((input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      const method = (init?.method || 'GET').toUpperCase()
      if (method === 'PATCH') return patch.promise
      if (url.startsWith('/api/admin/applications')) {
        gets += 1
        if (gets === 1) return initial.promise
        if (gets === 2) return stale.promise
        return later.promise
      }
      return Promise.resolve(jsonRes({}))
    })
    global.fetch = fetchMock as unknown as typeof fetch
    render(<PageContent />)
    await act(async () => {
      initial.resolve(jsonRes({ applications: [{ ...applied }], total: 1 }))
    })
    await screen.findByText('A社')

    await chooseStatus(rowOf('A社'), '書類選考中')
    fireEvent.click(within(rowOf('A社')).getByRole('button', { name: '更新' }))
    await waitFor(() => expect(patchCalls(fetchMock)).toHaveLength(1))

    // 保存完了前に絞り込みを変え、保存前の一覧を返す GET を始める
    selectStatusFilter(STATUS_LABELS.applied)
    await waitFor(() => expect(fetchMock.mock.calls.filter(isListGet)).toHaveLength(2))

    await act(async () => {
      patch.resolve(jsonRes({ id: 1, status: 'document_screening', notes: '' }))
    })
    await act(async () => {
      stale.resolve(jsonRes({ applications: [{ ...applied }], total: 1 }))
    })

    await waitFor(() => {
      expect(screen.queryByRole('status', { name: '応募を読み込み中' })).not.toBeInTheDocument()
    })
    expect(within(rowOf('A社')).getByRole('combobox')).toHaveTextContent('書類選考中')

    // 保存より後に始まった取得は、サーバの一覧で置き換える
    selectStatusFilter('すべて')
    await waitFor(() => expect(fetchMock.mock.calls.filter(isListGet)).toHaveLength(3))
    await act(async () => {
      later.resolve(
        jsonRes({
          applications: [{ ...applied, company_name: '更新後のA社', status: 'offered', notes: '' }],
          total: 1,
        }),
      )
    })
    expect(await screen.findByText('更新後のA社')).toBeInTheDocument()
    expect(screen.getByText(STATUS_LABELS.offered)).toBeInTheDocument()
    expect(screen.queryByText('書類選考中')).not.toBeInTheDocument()
    expect(screen.queryByRole('status', { name: '応募を読み込み中' })).not.toBeInTheDocument()
  })

  it('別の行を保存しても、先の行の失敗表示は残る', async () => {
    const fetchMock = mockApps((url) => {
      if (url.includes('/1/status')) throw new TypeError('Failed to fetch')
      return jsonRes({ id: 2, status: 'applied', notes: 'メモB' })
    }, TWO_APPS)
    render(<PageContent />)
    await screen.findByText('A社')
    fireEvent.click(within(rowOf('A社')).getByRole('button', { name: '更新' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('A社のステータスを更新できませんでした')
    fireEvent.click(within(rowOf('B社')).getByRole('button', { name: '更新' }))
    await waitFor(() => expect(patchCalls(fetchMock)).toHaveLength(2))
    expect(screen.getByRole('alert')).toHaveTextContent('A社のステータスを更新できませんでした')
    expect(screen.queryByText(/B社のステータスを更新できませんでした/)).not.toBeInTheDocument()
  })

  it('失敗後に保存中が解除され、もう一度押すと再送する', async () => {
    const fetchMock = mockApps(() => {
      throw new TypeError('Failed to fetch')
    })
    render(<PageContent />)
    await screen.findByText('A社')
    fireEvent.click(within(rowOf('A社')).getByRole('button', { name: '更新' }))
    await screen.findByRole('alert')
    await waitFor(() => {
      expect(within(rowOf('A社')).getByRole('button', { name: '更新' })).not.toBeDisabled()
    })
    fireEvent.click(within(rowOf('A社')).getByRole('button', { name: '更新' }))
    await waitFor(() => expect(patchCalls(fetchMock)).toHaveLength(2))
  })
})

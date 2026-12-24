/**
 * @jest-environment jsdom
 */
import { act, render, screen, fireEvent, waitFor } from '@testing-library/react'
import PageContent from '@/app/admin/users/page-content'

jest.mock('next/navigation', () => ({
  useRouter: () => ({ replace: jest.fn() }),
}))

const mockGetStoredUser = jest.fn((): { user_id: number; email?: string; is_admin: boolean } | null => ({ user_id: 1, email: 'admin@example.com', is_admin: true }))
jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => mockGetStoredUser(),
    getAdminFetchHeaders: () => ({}),
  },
}))

// 学校絞り込みUI(SchoolFilterSelect)は独自に fetch するため、本テストの対象外として固定する。
// 既定は担当校なし(restricted: false)。テストごとに差し替えられるよう jest.fn で持つ。
const mockGetAdminSchoolAccess = jest.fn(async () => ({ restricted: false, schools: [] }))
jest.mock('@/lib/admin/school-access', () => ({
  getAdminSchoolAccess: () => mockGetAdminSchoolAccess(),
}))

const USER = {
  id: 7,
  email: 'student@example.com',
  name: '学生 太郎',
  is_guest: false,
  is_admin: false,
  created_at: '2026-09-01',
  updated_at: '2026-09-01',
}

const originalFetch = global.fetch

/** 一覧取得(GET)は成功させ、その後の操作系リクエスト(PUT/DELETE)だけ結果を差し替える */
function mockListThen(operationResult: () => Promise<unknown>) {
  global.fetch = jest.fn().mockImplementation((_input: RequestInfo | URL, init?: RequestInit) => {
    const method = (init?.method || 'GET').toUpperCase()
    if (method === 'GET') {
      return Promise.resolve({
        ok: true,
        status: 200,
        text: async () => JSON.stringify({ users: [USER], total: 1 }),
      })
    }
    return operationResult()
  })
}

describe('管理ユーザー画面 通信失敗時の挙動 (#1066)', () => {
  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  it('権限切り替えが通信エラーで失敗しても、エラーが表示されボタンが操作可能に戻る', async () => {
    mockListThen(() => Promise.reject(new TypeError('Failed to fetch')))
    render(<PageContent />)

    const toggle = await screen.findByRole('button', { name: '管理者にする' })
    expect(toggle).not.toBeDisabled()

    fireEvent.click(toggle)
    fireEvent.click(await screen.findByRole('button', { name: '付与する' }))

    expect(await screen.findByText('通信エラーが発生しました。しばらくしてから再試行してください。')).toBeInTheDocument()
    // ローディング固着の回帰ガード: disabled のまま固まらないこと
    await waitFor(() => expect(screen.getByRole('button', { name: '管理者にする' })).not.toBeDisabled())
    expect(screen.getByRole('button', { name: '削除' })).not.toBeDisabled()
  })

  it('削除が通信エラーで失敗しても、エラーが表示されボタンが操作可能に戻る', async () => {
    mockListThen(() => Promise.reject(new TypeError('Failed to fetch')))
    render(<PageContent />)

    const remove = await screen.findByRole('button', { name: '削除' })
    fireEvent.click(remove)
    fireEvent.click(await screen.findByRole('button', { name: '完全削除する' }))

    expect(await screen.findByText('通信エラーが発生しました。しばらくしてから再試行してください。')).toBeInTheDocument()
    // 失敗しても確認ダイアログを開いたままにせず、画面のエラーが見えるよう閉じる
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    await waitFor(() => expect(screen.getByRole('button', { name: '削除' })).not.toBeDisabled())
  })

  it('サーバーがエラー文言を返した場合はその文言を表示する', async () => {
    mockListThen(async () => ({
      ok: false,
      status: 400,
      text: async () => JSON.stringify({ error: '自分自身の権限は変更できません' }),
    }))
    render(<PageContent />)

    fireEvent.click(await screen.findByRole('button', { name: '管理者にする' }))
    fireEvent.click(await screen.findByRole('button', { name: '付与する' }))

    expect(await screen.findByText('自分自身の権限は変更できません')).toBeInTheDocument()
    await waitFor(() => expect(screen.getByRole('button', { name: '管理者にする' })).not.toBeDisabled())
  })

  it('一覧取得が通信エラーで失敗したとき、黙って空にせずエラーを表示する', async () => {
    global.fetch = jest.fn().mockRejectedValue(new TypeError('Failed to fetch'))
    render(<PageContent />)

    expect(await screen.findByText('通信エラーが発生しました。しばらくしてから再試行してください。')).toBeInTheDocument()
  })

  it('一覧取得がALBのHTMLエラーページを受け取っても生HTMLを表示しない', async () => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: false,
      status: 503,
      text: async () => '<html><head><title>503 Service Temporarily Unavailable</title></head></html>',
    })
    render(<PageContent />)

    expect(await screen.findByText('ただいま接続できません。しばらくしてから再試行してください。')).toBeInTheDocument()
    expect(screen.queryByText(/<html>/)).not.toBeInTheDocument()
  })
})

// 完全削除の確認は window.confirm ではなく MUI の Dialog で行う（SOCAIAGENT-534）
describe('管理ユーザー画面 完全削除の確認ダイアログ', () => {
  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  function deleteCalls(fetchMock: jest.Mock) {
    return fetchMock.mock.calls.filter((c) => (c[1]?.method || '').toUpperCase() === 'DELETE')
  }

  function mockListAndDeleteOk() {
    let deleted = false
    const fetchMock = jest.fn().mockImplementation((_input: RequestInfo | URL, init?: RequestInit) => {
      const method = (init?.method || 'GET').toUpperCase()
      if (method === 'GET') {
        const body = deleted ? { users: [], total: 0 } : { users: [USER], total: 1 }
        return Promise.resolve({ ok: true, status: 200, text: async () => JSON.stringify(body) })
      }
      deleted = true
      return Promise.resolve({ ok: true, status: 200, text: async () => '{}' })
    })
    global.fetch = fetchMock as unknown as typeof fetch
    return fetchMock
  }

  it('削除を押すと確認ダイアログが出て、確定するまで DELETE を呼ばない', async () => {
    const confirmSpy = jest.spyOn(window, 'confirm')
    const fetchMock = mockListAndDeleteOk()
    render(<PageContent />)

    fireEvent.click(await screen.findByRole('button', { name: '削除' }))

    const dialog = await screen.findByRole('dialog', { name: 'ユーザーを完全削除' })
    expect(dialog).toHaveTextContent(
      'student@example.com を完全削除します。履歴書・面接動画を含む個人データは復元できません。よろしいですか？',
    )
    expect(screen.getByRole('button', { name: '完全削除する' })).toHaveClass('MuiButton-colorError')
    expect(deleteCalls(fetchMock)).toHaveLength(0)
    expect(confirmSpy).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: '完全削除する' }))

    await waitFor(() => expect(deleteCalls(fetchMock)).toHaveLength(1))
    expect(String(deleteCalls(fetchMock)[0][0])).toBe('/api/admin/users/7')
    await waitFor(() => expect(screen.queryByText('student@example.com')).not.toBeInTheDocument())
  })

  it('キャンセルすると DELETE を呼ばず、一覧もそのまま残る', async () => {
    const fetchMock = mockListAndDeleteOk()
    render(<PageContent />)

    fireEvent.click(await screen.findByRole('button', { name: '削除' }))
    fireEvent.click(await screen.findByRole('button', { name: 'キャンセル' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(deleteCalls(fetchMock)).toHaveLength(0)
    expect(screen.getByText('student@example.com')).toBeInTheDocument()
  })
})

// 担当校スコープの取得が失敗したとき、フェイルオープンして教員に権限変更ボタンを
// 見せていた(#1448)。バックエンドは403を返すので権限昇格ではないが、
// 「押せば必ず403になるボタンを出さない」という #1157 の意図が取得失敗時に崩れていた。
describe('管理ユーザー画面 担当校スコープの取得失敗 (#1448)', () => {
  afterEach(() => {
    global.fetch = originalFetch
    mockGetAdminSchoolAccess.mockImplementation(async () => ({ restricted: false, schools: [] }))
  })

  /** 一覧取得だけ成功させる */
  function mockListOk() {
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      status: 200,
      text: async () => JSON.stringify({ users: [USER], total: 1 }),
    })
  }

  it('担当校スコープの取得に失敗したら権限変更ボタンを出さず、失敗を表示する', async () => {
    // SchoolFilterSelect も同じ関数を呼ぶため Once だとそちらに消費される。
    // 画面全体で失敗する状況を再現したいので実装ごと差し替える。
    mockGetAdminSchoolAccess.mockImplementation(() => Promise.reject(new Error('boom')))
    mockListOk()
    render(<PageContent />)

    expect(await screen.findByText('権限情報の取得に失敗しました')).toBeInTheDocument()
    // 行が描画されたことを、権限とは無関係に常に出る削除ボタンで待つ
    await screen.findByRole('button', { name: '削除' })
    expect(screen.queryByRole('button', { name: '管理者にする' })).not.toBeInTheDocument()
  })

  it('担当校ありの管理者には権限変更ボタンを出さない', async () => {
    mockGetAdminSchoolAccess.mockImplementation(async () => ({ restricted: true, schools: [] }))
    mockListOk()
    render(<PageContent />)

    await screen.findByRole('button', { name: '削除' })
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: '管理者にする' })).not.toBeInTheDocument()
    })
  })

  it('担当校なしの管理者には従来どおり権限変更ボタンを出す', async () => {
    mockListOk()
    render(<PageContent />)

    expect(await screen.findByRole('button', { name: '管理者にする' })).toBeInTheDocument()
  })

  // 職員ロール付与UI(#1681 フォロー)。無制限管理者のみボタンが出て、
  // クリックで is_staff を PUT する。
  it('職員にするボタンを押すと is_staff:true を PUT する', async () => {
    const fetchMock = jest.fn().mockImplementation((_input: RequestInfo | URL, init?: RequestInit) => {
      const method = (init?.method || 'GET').toUpperCase()
      if (method === 'GET') {
        return Promise.resolve({ ok: true, status: 200, text: async () => JSON.stringify({ users: [USER], total: 1 }) })
      }
      return Promise.resolve({ ok: true, status: 200, text: async () => JSON.stringify({ ...USER, is_staff: true }) })
    })
    global.fetch = fetchMock as unknown as typeof fetch
    render(<PageContent />)

    fireEvent.click(await screen.findByRole('button', { name: '職員にする' }))
    fireEvent.click(await screen.findByRole('button', { name: '付与する' }))

    await waitFor(() => {
      const putCall = fetchMock.mock.calls.find((c) => (c[1]?.method || '').toUpperCase() === 'PUT')
      expect(putCall).toBeTruthy()
      expect(JSON.parse(putCall![1].body)).toEqual({ is_staff: true })
    })
  })

  it('更新日時を UTC として整形して表示する', async () => {
    const updatedAt = '2026-11-30 05:12:33'
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      status: 200,
      text: async () => JSON.stringify({ users: [{ ...USER, updated_at: updatedAt }], total: 1 }),
    }) as unknown as typeof fetch
    render(<PageContent />)
    expect(await screen.findByText('2026/11/30 14:12:33')).toBeInTheDocument()
    expect(screen.queryByText(updatedAt)).not.toBeInTheDocument()
    expect(screen.queryByText('2026/11/30 5:12:33')).not.toBeInTheDocument()
  })
})

const EMPTY_USERS = '該当するユーザーがいません。'
const PAGE_ONE_LABEL = '1\u201325 / 25\u4ef6'
const PAGE_TWO_LABEL = '26\u201350 / 50\u4ef6'

function makeUsers(count: number) {
  return Array.from({ length: count }, (_, index) => {
    const n = index + 1
    return {
      ...USER,
      id: n,
      email: `user${n}@example.com`,
      name: `U${n}`,
    }
  })
}

function listGets(fetchMock: jest.Mock): string[] {
  return fetchMock.mock.calls
    .filter((call) => ((call[1]?.method as string | undefined) || 'GET').toUpperCase() === 'GET')
    .map((call) => String(call[0]))
    .filter((url) => url.startsWith('/api/admin/users'))
}

function mockPagedList(state: { deleted: boolean }, totalBefore: number) {
  const fetchMock = jest.fn().mockImplementation((input: RequestInfo | URL, init?: RequestInit) => {
    const method = (init?.method || 'GET').toUpperCase()
    if (method === 'DELETE') {
      state.deleted = true
      return Promise.resolve({ ok: true, status: 200, text: async () => '{}' })
    }
    const url = new URL(String(input), 'http://localhost')
    const offset = Number(url.searchParams.get('offset') || 0)
    const all = makeUsers(state.deleted ? totalBefore - 1 : totalBefore)
    const users = all.slice(offset, offset + 25)
    return Promise.resolve({
      ok: true,
      status: 200,
      text: async () => JSON.stringify({ users, total: all.length }),
    })
  })
  global.fetch = fetchMock as unknown as typeof fetch
  return fetchMock
}

function watchText(text: string) {
  let seen = document.body.textContent?.includes(text) ?? false
  const observer = new MutationObserver(() => {
    if (document.body.textContent?.includes(text)) seen = true
  })
  observer.observe(document.body, { subtree: true, childList: true, characterData: true })
  return {
    saw: () => seen,
    stop: () => observer.disconnect(),
  }
}

async function confirmDelete() {
  fireEvent.click(screen.getByRole('button', { name: '削除' }))
  fireEvent.click(await screen.findByRole('button', { name: '完全削除する' }))
}

describe('管理ユーザー画面 最終ページの削除', () => {
  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  it('最終ページの最後の 1 件を削除すると前のページに戻る', async () => {
    const fetchMock = mockPagedList({ deleted: false }, 26)
    render(<PageContent />)

    await screen.findByText('U1')
    fireEvent.click(screen.getByRole('button', { name: 'Go to next page' }))
    await screen.findByText('U26')

    const empty = watchText(EMPTY_USERS)
    await confirmDelete()

    expect(await screen.findByText('U1')).toBeInTheDocument()
    expect(screen.getByText(PAGE_ONE_LABEL)).toBeInTheDocument()
    expect(screen.queryByText(EMPTY_USERS)).not.toBeInTheDocument()
    expect(empty.saw()).toBe(false)
    empty.stop()
    expect(listGets(fetchMock).some((url) => url.includes('offset=0'))).toBe(true)
    expect(screen.queryByText('U26')).not.toBeInTheDocument()
  })

  it('1 ページ目で最後の 1 件を削除すると空状態', async () => {
    let deleted = false
    const fetchMock = jest.fn().mockImplementation((_input: RequestInfo | URL, init?: RequestInit) => {
      const method = (init?.method || 'GET').toUpperCase()
      if (method === 'DELETE') {
        deleted = true
        return Promise.resolve({ ok: true, status: 200, text: async () => '{}' })
      }
      const body = deleted ? { users: [], total: 0 } : { users: [USER], total: 1 }
      return Promise.resolve({ ok: true, status: 200, text: async () => JSON.stringify(body) })
    })
    global.fetch = fetchMock as unknown as typeof fetch
    render(<PageContent />)

    await screen.findByText('student@example.com')
    await confirmDelete()

    expect(await screen.findByText(EMPTY_USERS)).toBeInTheDocument()
    await waitFor(() => expect(listGets(fetchMock)).toHaveLength(2))
    await act(async () => { await new Promise((r) => setTimeout(r, 50)) })
    expect(listGets(fetchMock)).toHaveLength(2)
    expect(listGets(fetchMock).some((url) => url.includes('offset=-'))).toBe(false)
  })

  it('削除後の再取得が終わるまで削除した行を出さない', async () => {
    let releaseList: () => void = () => {}
    let listCount = 0
    global.fetch = jest.fn().mockImplementation((_input: RequestInfo | URL, init?: RequestInit) => {
      const method = (init?.method || 'GET').toUpperCase()
      if (method === 'DELETE') {
        return Promise.resolve({ ok: true, status: 200, text: async () => '{}' })
      }
      listCount += 1
      if (listCount === 1) {
        return Promise.resolve({
          ok: true,
          status: 200,
          text: async () => JSON.stringify({ users: [USER], total: 1 }),
        })
      }
      return new Promise((resolve) => {
        releaseList = () => resolve({
          ok: true,
          status: 200,
          text: async () => JSON.stringify({ users: [], total: 0 }),
        })
      })
    }) as unknown as typeof fetch
    render(<PageContent />)

    await screen.findByText('学生 太郎')
    await confirmDelete()

    expect(await screen.findByRole('status', { name: 'ユーザーを読み込み中' })).toBeInTheDocument()
    expect(screen.queryByText('学生 太郎')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '削除' })).not.toBeInTheDocument()

    await act(async () => { releaseList() })
    expect(await screen.findByText(EMPTY_USERS)).toBeInTheDocument()
  })

  it('途中のページで削除すると同じページに留まる', async () => {
    const fetchMock = mockPagedList({ deleted: false }, 51)
    render(<PageContent />)

    await screen.findByText('U1')
    const offset0Before = listGets(fetchMock).filter((url) => url.includes('offset=0')).length
    fireEvent.click(screen.getByRole('button', { name: 'Go to next page' }))
    await screen.findByText('U26')
    fireEvent.click(screen.getAllByRole('button', { name: '削除' })[0])
    fireEvent.click(await screen.findByRole('button', { name: '完全削除する' }))

    expect(await screen.findByText(PAGE_TWO_LABEL)).toBeInTheDocument()
    await waitFor(() => {
      const offset25 = listGets(fetchMock).filter((url) => url.includes('offset=25'))
      expect(offset25.length).toBeGreaterThanOrEqual(2)
    })
    expect(listGets(fetchMock).filter((url) => url.includes('offset=0'))).toHaveLength(offset0Before)
  })

  it('削除に失敗したら再取得しない', async () => {
    const fetchMock = jest.fn().mockImplementation((_input: RequestInfo | URL, init?: RequestInit) => {
      const method = (init?.method || 'GET').toUpperCase()
      if (method === 'DELETE') {
        return Promise.resolve({
          ok: false,
          status: 500,
          text: async () => JSON.stringify({ error: 'ユーザー削除に失敗しました' }),
        })
      }
      return Promise.resolve({
        ok: true,
        status: 200,
        text: async () => JSON.stringify({ users: [USER], total: 1 }),
      })
    })
    global.fetch = fetchMock as unknown as typeof fetch
    render(<PageContent />)

    await screen.findByText('student@example.com')
    const getsBefore = listGets(fetchMock).length
    await confirmDelete()

    expect(await screen.findByText('ユーザー削除に失敗しました')).toBeInTheDocument()
    expect(screen.getByText('student@example.com')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(listGets(fetchMock)).toHaveLength(getsBefore)
  })
})

// 権限の付与・剥奪は確認してから実行し、完了を通知する（SOCAIAGENT-1010）
describe('管理ユーザー画面 権限変更の確認と完了通知 (SOCAIAGENT-1010)', () => {
  afterEach(() => {
    global.fetch = originalFetch
  })

  function putCalls(fetchMock: jest.Mock) {
    return fetchMock.mock.calls.filter((c) => (c[1]?.method || '').toUpperCase() === 'PUT')
  }

  function mockUser(user: Record<string, unknown>) {
    const fetchMock = jest.fn().mockImplementation((_input: RequestInfo | URL, init?: RequestInit) => {
      const method = (init?.method || 'GET').toUpperCase()
      const body = method === 'GET' ? { users: [user], total: 1 } : { ...user, ...JSON.parse(String(init?.body)) }
      return Promise.resolve({ ok: true, status: 200, text: async () => JSON.stringify(body) })
    })
    global.fetch = fetchMock as unknown as typeof fetch
    return fetchMock
  }

  const cases = [
    { label: '管理者にする', user: USER, confirm: '付与する', notice: 'student@example.com に管理者権限を付与しました', body: { is_admin: true } },
    { label: '管理者権限を外す', user: { ...USER, is_admin: true }, confirm: '外す', notice: 'student@example.com の管理者権限を外しました', body: { is_admin: false } },
    { label: '職員にする', user: USER, confirm: '付与する', notice: 'student@example.com に職員権限を付与しました', body: { is_staff: true } },
    { label: '職員を外す', user: { ...USER, is_staff: true }, confirm: '外す', notice: 'student@example.com の職員権限を外しました', body: { is_staff: false } },
  ]

  it.each(cases)('$label: 確認ダイアログで確定するまで PUT せず、確定後に完了を通知する', async ({ label, user, confirm, notice, body }) => {
    const fetchMock = mockUser(user)
    render(<PageContent />)

    fireEvent.click(await screen.findByRole('button', { name: label }))
    expect(await screen.findByRole('dialog')).toHaveTextContent('student@example.com')
    expect(putCalls(fetchMock)).toHaveLength(0)

    fireEvent.click(screen.getByRole('button', { name: confirm }))

    await waitFor(() => expect(putCalls(fetchMock)).toHaveLength(1))
    expect(JSON.parse(putCalls(fetchMock)[0][1].body)).toEqual(body)
    expect(await screen.findByText(notice)).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('キャンセルすると PUT せず、通知も出さない', async () => {
    const fetchMock = mockUser(USER)
    render(<PageContent />)

    fireEvent.click(await screen.findByRole('button', { name: '管理者にする' }))
    fireEvent.click(await screen.findByRole('button', { name: 'キャンセル' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(putCalls(fetchMock)).toHaveLength(0)
    expect(screen.queryByText(/権限を付与しました/)).not.toBeInTheDocument()
  })

  it('失敗したときは完了通知を出さない', async () => {
    mockListThen(() => Promise.reject(new TypeError('Failed to fetch')))
    render(<PageContent />)

    fireEvent.click(await screen.findByRole('button', { name: '管理者にする' }))
    fireEvent.click(await screen.findByRole('button', { name: '付与する' }))

    expect(await screen.findByText('通信エラーが発生しました。しばらくしてから再試行してください。')).toBeInTheDocument()
    expect(screen.queryByText(/権限を付与しました/)).not.toBeInTheDocument()
  })

  it('管理者権限の説明は「すべての操作」、職員権限の説明は担当校の範囲に限る', async () => {
    mockUser(USER)
    render(<PageContent />)

    fireEvent.click(await screen.findByRole('button', { name: '管理者にする' }))
    expect(await screen.findByRole('dialog')).toHaveTextContent('管理画面のすべての操作ができるようになります')
    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    fireEvent.click(await screen.findByRole('button', { name: '職員にする' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('担当校')
    expect(dialog).not.toHaveTextContent('すべての操作')
  })

  it('管理者情報が取れないまま確定しても、確認ダイアログは閉じる', async () => {
    mockUser(USER)
    render(<PageContent />)

    fireEvent.click(await screen.findByRole('button', { name: '管理者にする' }))
    mockGetStoredUser.mockReturnValueOnce(null)
    fireEvent.click(await screen.findByRole('button', { name: '付与する' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(putCalls(global.fetch as jest.Mock)).toHaveLength(0)
  })
})

// SOCAIAGENT-1015: 取得前・取得失敗のときに「該当するユーザーがいません」を出さない（0 件と誤解させない）
describe('管理ユーザー画面 取得前と取得失敗の表示', () => {
  const EMPTY = '該当するユーザーがいません。'

  /** 一覧（/api/admin/users?...）の応答だけを順に差し替える。学校の絞り込みなど、ほかの取得は空で返す */
  function mockUserList(...results: Array<() => Promise<unknown>>) {
    const queue = [...results]
    global.fetch = jest.fn().mockImplementation((input: RequestInfo | URL) => {
      if (String(input).startsWith('/api/admin/users?')) {
        const next = queue.shift()
        if (!next) throw new Error('一覧の取得が想定より多い')
        return next()
      }
      return Promise.resolve({ ok: true, status: 200, text: async () => '{}' })
    })
  }

  const ok = (users: unknown[]) => () =>
    Promise.resolve({ ok: true, status: 200, text: async () => JSON.stringify({ users, total: users.length }) })

  afterEach(() => {
    global.fetch = originalFetch
  })

  it('一覧の応答が来るまでは Skeleton を出し、「該当するユーザーがいません」を出さない', async () => {
    mockUserList(() => new Promise(() => {}))
    render(<PageContent />)

    expect(await screen.findByRole('status', { name: 'ユーザーを読み込み中' })).toBeInTheDocument()
    expect(screen.queryByText(EMPTY)).not.toBeInTheDocument()
  })

  it('取得に失敗したらエラーと再読み込みを出し、空の表示は出さない。再読み込みで回復する', async () => {
    mockUserList(() => Promise.reject(new TypeError('Failed to fetch')), ok([USER]))
    render(<PageContent />)

    expect(await screen.findByText('ユーザー一覧を取得できませんでした')).toBeInTheDocument()
    expect(screen.queryByText(EMPTY)).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '再読み込み' }))

    expect(await screen.findByText('学生 太郎')).toBeInTheDocument()
    expect(screen.queryByText('ユーザー一覧を取得できませんでした')).not.toBeInTheDocument()
  })

  it('取得できて 0 件のときは「該当するユーザーがいません」を出す', async () => {
    mockUserList(ok([]))
    render(<PageContent />)

    expect(await screen.findByText(EMPTY)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '再読み込み' })).not.toBeInTheDocument()
  })
})

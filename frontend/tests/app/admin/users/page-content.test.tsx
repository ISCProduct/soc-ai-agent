/**
 * @jest-environment jsdom
 */
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import PageContent from '@/app/admin/users/page-content'

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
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
    const fetchMock = jest.fn().mockImplementation((_input: RequestInfo | URL, init?: RequestInit) => {
      const method = (init?.method || 'GET').toUpperCase()
      if (method === 'GET') {
        return Promise.resolve({ ok: true, status: 200, text: async () => JSON.stringify({ users: [USER], total: 1 }) })
      }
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

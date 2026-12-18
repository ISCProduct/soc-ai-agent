/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/profile/page-content'

// SOCAIAGENT-544 / #2091: プロフィールの画面の重要な分岐（退会・Google カレンダーの連携状態・保存・初回の入力）を確かめる

const mockReplace = jest.fn()
const mockPush = jest.fn()
// 画面は router と searchParams を useEffect の依存に入れている。描くたびに別の物を返すと
// 取り直しが止まらなくなるので、テストの間は同じ物を返す（本物の Next.js と同じ）
const mockRouter = { replace: mockReplace, push: mockPush }
let mockSearchParams = new URLSearchParams()
jest.mock('next/navigation', () => ({
  useRouter: () => mockRouter,
  useSearchParams: () => mockSearchParams,
}))

type StoredUser = {
  user_id: number
  email: string
  name?: string
  target_level?: string
  school_name?: string
  certifications_acquired?: string
  certifications_in_progress?: string
  is_guest?: boolean
  oauth_provider?: string
}

let mockStoredUser: StoredUser | null = null
const mockLogout = jest.fn()
const mockUpdateProfile = jest.fn()
const mockSaveAuth = jest.fn()
jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => mockStoredUser,
    getUserFetchHeaders: () => ({ 'X-User-ID': '1' }),
    logout: () => mockLogout(),
    updateProfile: (...args: unknown[]) => mockUpdateProfile(...args),
    saveAuth: (...args: unknown[]) => mockSaveAuth(...args),
  },
}))

// 別の API を呼ぶ部品は、この画面のテストでは描かない
jest.mock('@/components/github-skills', () => ({ __esModule: true, default: () => null }))
jest.mock('@/components/profile/GrowthHistoryCard', () => ({ GrowthHistoryCard: () => null }))
jest.mock('@/components/profile/ScoutPreferencesCard', () => ({ ScoutPreferencesCard: () => null }))
jest.mock('@/components/profile/TrainingConsentCard', () => ({ TrainingConsentCard: () => null }))
jest.mock('@/app/profile/components/NotificationSettingsCard', () => ({
  NotificationSettingsCard: () => <div data-testid="notification-settings-card" />,
}))
jest.mock('@/components/profile/TechnologySkillsCard', () => ({ TechnologySkillsCard: () => null }))
jest.mock('@/components/layout/StudentThemeToggle', () => ({ StudentThemeToggle: () => null }))

const USER: StoredUser = {
  user_id: 1,
  email: 'student@example.com',
  name: '山田 花子',
  target_level: '新卒',
  school_name: '架空A1専門学校',
  certifications_acquired: '基本情報技術者',
  certifications_in_progress: '応用情報技術者',
}

type Reply = { status: number; body?: unknown } | Error
type Routes = Partial<Record<'status' | 'connect' | 'disconnect' | 'account' | 'schools', Reply | Reply[]>>

const originalFetch = global.fetch

function mockFetch(routes: Routes = {}) {
  const queues = Object.fromEntries(
    Object.entries(routes).map(([k, v]) => [k, Array.isArray(v) ? [...v] : [v]]),
  ) as Record<string, Reply[]>
  const next = (key: string, fallback: Reply): Reply => {
    const q = queues[key]
    if (!q || q.length === 0) return fallback
    return q.length > 1 ? q.shift()! : q[0]
  }
  const fetchMock = jest.fn().mockImplementation(async (input: RequestInfo | URL) => {
    const url = String(input)
    let reply: Reply
    if (url === '/api/google-calendar/status') reply = next('status', { status: 200, body: { connected: false } })
    else if (url === '/api/google-calendar/connect') reply = next('connect', { status: 200, body: { auth_url: 'https://accounts.google.com/o/oauth2/auth' } })
    else if (url === '/api/google-calendar/disconnect') reply = next('disconnect', { status: 200, body: {} })
    else if (url === '/api/auth/account') reply = next('account', { status: 200, body: {} })
    // 学校の選択肢は利用者の学園の学校から出す（SOCAIAGENT-988）
    else if (url === '/api/bff/user/schools')
      reply = next('schools', { status: 200, body: { schools: [{ id: 1, name: '架空A1専門学校' }, { id: 2, name: '架空A2専門学校' }] } })
    else throw new Error(`想定外の URL: ${url}`)
    if (reply instanceof Error) throw reply
    return { ok: reply.status >= 200 && reply.status < 300, status: reply.status, json: async () => reply.body }
  })
  global.fetch = fetchMock as unknown as typeof fetch
  return fetchMock
}

function calls(fetchMock: jest.Mock, url: string) {
  return fetchMock.mock.calls.filter((c) => String(c[0]) === url)
}

describe('プロフィールの画面', () => {
  beforeEach(() => {
    mockStoredUser = { ...USER }
    mockSearchParams = new URLSearchParams()
    mockReplace.mockClear()
    mockPush.mockClear()
    mockLogout.mockClear()
    mockUpdateProfile.mockReset()
    mockSaveAuth.mockReset()
  })

  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
  })

  it('ログインしていなければ、ログインの画面へ移り、カレンダーの状態も取りに行かない', () => {
    mockStoredUser = null
    const fetchMock = mockFetch()
    render(<PageContent />)
    expect(mockReplace).toHaveBeenCalledWith('/login')
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('保存されている情報を入力欄に入れて出す（決まった学校は選択肢、資格は分けて出す）', async () => {
    mockFetch()
    render(<PageContent />)
    expect(await screen.findByRole('heading', { name: 'プロフィール編集' })).toBeInTheDocument()
    expect(screen.getByLabelText(/名前/)).toHaveValue('山田 花子')
    // 学校の一覧（API）が届くと、保存されている学校名が選択肢になる
    await waitFor(() => expect(screen.getByRole('combobox', { name: /学校名/ })).toHaveTextContent('架空A1専門学校'))
    expect(screen.queryByLabelText(/学校名（その他）/)).not.toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: /取得資格/ })).toHaveTextContent('基本情報技術者')
    expect(screen.getByLabelText(/勉強中の資格/)).toHaveValue('応用情報技術者')
  })

  describe('学校の選択肢（SOCAIAGENT-988）', () => {
    it('学校の選択肢は、利用者の学園の学校の一覧（API）から出す', async () => {
      mockFetch()
      render(<PageContent />)
      await screen.findByRole('heading', { name: 'プロフィール編集' })
      fireEvent.mouseDown(screen.getByRole('combobox', { name: /学校名/ }))
      const options = (await screen.findAllByRole('option')).map((o) => o.textContent)
      expect(options).toEqual(['架空A1専門学校', '架空A2専門学校', 'その他'])
    })

    it('学園に学校が無ければ「その他」で入力する', async () => {
      mockStoredUser = { ...USER, school_name: '' }
      mockFetch({ schools: { status: 200, body: { schools: [] } } })
      render(<PageContent />)
      await screen.findByRole('heading', { name: 'プロフィール編集' })
      fireEvent.mouseDown(screen.getByRole('combobox', { name: /学校名/ }))
      expect((await screen.findAllByRole('option')).map((o) => o.textContent)).toEqual(['その他'])
    })

    it('一覧を読み込めなければ、そのことを出し、学校名は入力できる', async () => {
      mockFetch({ schools: { status: 500, body: {} } })
      render(<PageContent />)
      expect(await screen.findByText(/学校の一覧を読み込めませんでした/)).toBeInTheDocument()
      expect(screen.getByLabelText(/学校名（その他）/)).toHaveValue('架空A1専門学校')
    })
  })

  describe('アカウントの退会', () => {
    async function openAndConfirm() {
      fireEvent.click(await screen.findByRole('button', { name: 'アカウントを退会する' }))
      const dialog = await screen.findByRole('dialog', { name: 'アカウントを退会しますか？' })
      fireEvent.click(within(dialog).getByRole('button', { name: '退会する' }))
      return dialog
    }

    it('退会の API を DELETE で1回呼び、ログアウトしてログインの画面（退会済みの印つき）へ移る', async () => {
      const fetchMock = mockFetch()
      render(<PageContent />)
      await openAndConfirm()

      await waitFor(() => expect(mockReplace).toHaveBeenCalledWith('/login?deleted=1'))
      const deletes = calls(fetchMock, '/api/auth/account')
      expect(deletes).toHaveLength(1)
      expect(deletes[0][1]).toEqual({ method: 'DELETE', headers: { 'X-User-ID': '1' } })
      expect(mockLogout).toHaveBeenCalledTimes(1)
    })

    it('サーバーが失敗を返したら、サーバーの文言は出さず、ダイアログの中に決まった文言を出す。ログアウトしない', async () => {
      mockFetch({ account: { status: 500, body: { error: 'internal: db connection refused' } } })
      render(<PageContent />)
      const dialog = await openAndConfirm()

      expect(await within(dialog).findByText('退会できませんでした。時間をおいてもう一度お試しください')).toBeInTheDocument()
      expect(screen.queryByText(/db connection refused/)).not.toBeInTheDocument()
      expect(mockLogout).not.toHaveBeenCalled()
      expect(mockReplace).not.toHaveBeenCalledWith('/login?deleted=1')
    })

    it('通信が失敗したら、通信を確かめる文言を出す。キャンセルで閉じると文言も消える', async () => {
      mockFetch({ account: new Error('network down') })
      render(<PageContent />)
      const dialog = await openAndConfirm()

      expect(await within(dialog).findByText('退会できませんでした。通信を確かめてもう一度お試しください')).toBeInTheDocument()
      fireEvent.click(within(dialog).getByRole('button', { name: 'キャンセル' }))
      await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

      fireEvent.click(screen.getByRole('button', { name: 'アカウントを退会する' }))
      const reopened = await screen.findByRole('dialog', { name: 'アカウントを退会しますか？' })
      expect(within(reopened).queryByText(/退会できませんでした/)).not.toBeInTheDocument()
    })
  })

  describe('Google カレンダーの連携の状態', () => {
    it('連携済みなら「連携済み」と解除のボタンを出す', async () => {
      mockFetch({ status: { status: 200, body: { connected: true } } })
      render(<PageContent />)
      expect(await screen.findByText('連携済み')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: '連携を解除する' })).toBeInTheDocument()
    })

    it('状態の取得がサーバーの失敗なら、「未連携」と誤って出さず、警告と再試行を出す。再試行で取り直す', async () => {
      const fetchMock = mockFetch({ status: [{ status: 500 }, { status: 200, body: { connected: true } }] })
      render(<PageContent />)

      expect(await screen.findByText(/連携状態を確認できませんでした/)).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Googleカレンダーと連携する' })).not.toBeInTheDocument()

      fireEvent.click(screen.getByRole('button', { name: '再試行' }))
      expect(await screen.findByText('連携済み')).toBeInTheDocument()
      expect(screen.queryByText(/連携状態を確認できませんでした/)).not.toBeInTheDocument()
      expect(calls(fetchMock, '/api/google-calendar/status')).toHaveLength(2)
    })

    it('状態の取得が通信の失敗でも、警告と再試行を出す', async () => {
      mockFetch({ status: new Error('network down') })
      render(<PageContent />)
      expect(await screen.findByText(/連携状態を確認できませんでした/)).toBeInTheDocument()
      expect(screen.getByRole('button', { name: '再試行' })).toBeInTheDocument()
    })

    it('ログインが切れている（401）ときは、警告を出さず、連携のボタンを出す', async () => {
      mockFetch({ status: { status: 401 } })
      render(<PageContent />)
      expect(await screen.findByRole('button', { name: 'Googleカレンダーと連携する' })).toBeInTheDocument()
      expect(screen.queryByText(/連携状態を確認できませんでした/)).not.toBeInTheDocument()
    })

    it('連携から戻ってきたとき（calendar_connected=1）は、連携したことを知らせる', async () => {
      mockSearchParams = new URLSearchParams('calendar_connected=1')
      mockFetch({ status: { status: 200, body: { connected: true } } })
      render(<PageContent />)
      expect(await screen.findByText('Googleカレンダーと連携しました')).toBeInTheDocument()
      expect(mockReplace).toHaveBeenCalledWith('/profile')
    })

    it('連携のクエリを消しても、メッセージは残り、入力と取得はやり直さない', async () => {
      mockSearchParams = new URLSearchParams('calendar_connected=1')
      const fetchMock = mockFetch({ status: { status: 200, body: { connected: true } } })
      const { rerender } = render(<PageContent />)
      expect(await screen.findByText('Googleカレンダーと連携しました')).toBeInTheDocument()
      const statusCalls = calls(fetchMock, '/api/google-calendar/status').length
      fireEvent.change(screen.getByLabelText(/名前/), { target: { value: '入力途中' } })

      mockSearchParams = new URLSearchParams()
      rerender(<PageContent />)
      expect(screen.getByText('Googleカレンダーと連携しました')).toBeInTheDocument()
      expect(screen.getByLabelText(/名前/)).toHaveValue('入力途中')
      expect(calls(fetchMock, '/api/google-calendar/status')).toHaveLength(statusCalls)
    })

    it('連携に失敗して戻ってきたとき（calendar_error）は、失敗を知らせる', async () => {
      mockSearchParams = new URLSearchParams('calendar_error=access_denied')
      mockFetch()
      render(<PageContent />)
      expect(await screen.findByText('Googleカレンダーの連携に失敗しました')).toBeInTheDocument()
      expect(mockReplace).toHaveBeenCalledWith('/profile')
    })

    it('連携の開始で、Google 以外の URL が返ってきたら移らず、失敗を知らせる', async () => {
      mockFetch({ connect: { status: 200, body: { auth_url: 'https://evil.example.com/oauth' } } })
      render(<PageContent />)
      fireEvent.click(await screen.findByRole('button', { name: 'Googleカレンダーと連携する' }))
      expect(await screen.findByText('Googleカレンダー連携の開始に失敗しました')).toBeInTheDocument()
    })

    it('連携の開始の API が失敗したら、失敗を知らせる', async () => {
      mockFetch({ connect: { status: 500 } })
      render(<PageContent />)
      fireEvent.click(await screen.findByRole('button', { name: 'Googleカレンダーと連携する' }))
      expect(await screen.findByText('Googleカレンダー連携の開始に失敗しました')).toBeInTheDocument()
    })

    it('連携を解除すると、DELETE を呼び、未連携に戻して知らせる', async () => {
      const fetchMock = mockFetch({ status: { status: 200, body: { connected: true } } })
      render(<PageContent />)
      fireEvent.click(await screen.findByRole('button', { name: '連携を解除する' }))

      expect(await screen.findByText('Googleカレンダーの連携を解除しました')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Googleカレンダーと連携する' })).toBeInTheDocument()
      expect(calls(fetchMock, '/api/google-calendar/disconnect')[0][1]).toMatchObject({ method: 'DELETE' })
    })

    it.each([
      ['サーバーの失敗', { status: 500 } as Reply, '連携解除に失敗しました'],
      ['通信の失敗', new Error('network down') as Reply, '通信できませんでした。接続を確かめてもう一度お試しください'],
    ])('連携の解除が %s なら、連携済みのまま失敗を知らせる', async (_label, reply, message) => {
      mockFetch({ status: { status: 200, body: { connected: true } }, disconnect: reply })
      render(<PageContent />)
      fireEvent.click(await screen.findByRole('button', { name: '連携を解除する' }))

      expect(await screen.findByText(message)).toBeInTheDocument()
      expect(screen.getByText('連携済み')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: '連携を解除する' })).toBeInTheDocument()
    })

    it('ゲストには、カレンダーの連携の欄を出さない', async () => {
      mockStoredUser = { ...USER, is_guest: true }
      mockFetch()
      render(<PageContent />)
      expect(await screen.findByRole('heading', { name: 'プロフィール編集' })).toBeInTheDocument()
      expect(screen.queryByText('Googleカレンダー連携')).not.toBeInTheDocument()
    })
  })

  describe('予定の通知の設定（SOCAIAGENT-603）', () => {
    it('ログインした学生には、予定の通知の設定を出す', async () => {
      mockFetch()
      render(<PageContent />)
      expect(await screen.findByRole('heading', { name: 'プロフィール編集' })).toBeInTheDocument()
      expect(screen.getByTestId('notification-settings-card')).toBeInTheDocument()
    })

    it('ゲストには、予定の通知の設定を出さない', async () => {
      mockStoredUser = { ...USER, is_guest: true }
      mockFetch()
      render(<PageContent />)
      expect(await screen.findByRole('heading', { name: 'プロフィール編集' })).toBeInTheDocument()
      expect(screen.queryByTestId('notification-settings-card')).not.toBeInTheDocument()
    })
  })

  describe('保存', () => {
    it('入力した内容で保存し、保存したことを知らせる', async () => {
      mockFetch()
      mockUpdateProfile.mockResolvedValue({ token: 't' })
      render(<PageContent />)

      fireEvent.change(await screen.findByLabelText(/名前/), { target: { value: '山田 太郎' } })
      fireEvent.click(screen.getByRole('button', { name: '保存する' }))

      expect(await screen.findByText('プロフィールを保存しました')).toBeInTheDocument()
      expect(mockUpdateProfile).toHaveBeenCalledWith(1, '山田 太郎', '新卒', '架空A1専門学校', '基本情報技術者', '応用情報技術者')
      expect(mockSaveAuth).toHaveBeenCalledWith({ token: 't' })
      // 初回ではないので、ホームへは移らない
      expect(mockReplace).not.toHaveBeenCalledWith('/')
    })

    it('保存に失敗したら、その文言を出す', async () => {
      mockFetch()
      mockUpdateProfile.mockRejectedValue(new Error('名前が長すぎます'))
      render(<PageContent />)

      fireEvent.click(await screen.findByRole('button', { name: '保存する' }))
      expect(await screen.findByText('名前が長すぎます')).toBeInTheDocument()
      expect(screen.queryByText('プロフィールを保存しました')).not.toBeInTheDocument()
    })

    it('区分が未設定（初回）なら、はじめの入力として出し、登録したらホームへ移る。学校が選択肢に無ければ「その他」に入れる', async () => {
      mockStoredUser = { user_id: 1, email: 'new@example.com', school_name: '架空の専門学校' }
      mockFetch()
      mockUpdateProfile.mockResolvedValue({ token: 't' })
      render(<PageContent />)

      expect(await screen.findByRole('heading', { name: 'はじめに情報を入力してください' })).toBeInTheDocument()
      expect(screen.getByText('診断の質問内容を最適化するために必要です。')).toBeInTheDocument()
      expect(screen.getByLabelText(/学校名（その他）/)).toHaveValue('架空の専門学校')

      fireEvent.change(screen.getByLabelText(/名前/), { target: { value: '新入 生' } })
      fireEvent.click(screen.getByRole('button', { name: '登録して診断を始める' }))

      await waitFor(() => expect(mockReplace).toHaveBeenCalledWith('/'))
      expect(mockUpdateProfile).toHaveBeenCalledWith(1, '新入 生', '新卒', '架空の専門学校', '', '')
    })

    it('全角空白だけの名前は送らない', async () => {
      mockFetch()
      render(<PageContent />)
      fireEvent.change(await screen.findByLabelText(/名前/), { target: { value: '　' } })
      fireEvent.click(screen.getByRole('button', { name: '保存する' }))
      expect(await screen.findByText('名前を入力してください')).toBeInTheDocument()
      expect(mockUpdateProfile).not.toHaveBeenCalled()
    })

    it('空白だけの名前は送らず、前後の空白は除いて送る', async () => {
      mockFetch()
      mockUpdateProfile.mockResolvedValue({ token: 't' })
      render(<PageContent />)
      fireEvent.change(await screen.findByLabelText(/名前/), { target: { value: '   ' } })
      fireEvent.click(screen.getByRole('button', { name: '保存する' }))
      expect(await screen.findByText('名前を入力してください')).toBeInTheDocument()
      expect(mockUpdateProfile).not.toHaveBeenCalled()

      fireEvent.change(screen.getByLabelText(/名前/), { target: { value: '  山田 太郎  ' } })
      fireEvent.click(screen.getByRole('button', { name: '保存する' }))
      await waitFor(() =>
        expect(mockUpdateProfile).toHaveBeenCalledWith(1, '山田 太郎', '新卒', '架空A1専門学校', '基本情報技術者', '応用情報技術者'),
      )
    })

    it('その他の学校名が空白だけなら送らない', async () => {
      mockStoredUser = { ...USER, school_name: '架空の専門学校' }
      mockFetch()
      render(<PageContent />)
      fireEvent.change(await screen.findByLabelText(/学校名（その他）/), { target: { value: '   ' } })
      fireEvent.click(screen.getByRole('button', { name: '保存する' }))
      expect(await screen.findByText('学校名を入力してください')).toBeInTheDocument()
      expect(mockUpdateProfile).not.toHaveBeenCalled()
    })
  })
})

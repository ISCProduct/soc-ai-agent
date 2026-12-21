/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { NotificationSettingsCard } from '@/app/profile/components/NotificationSettingsCard'

// SOCAIAGENT-603: 予定の通知の設定のカード。

jest.mock('@/lib/auth', () => ({
  authService: {
    getUserFetchHeaders: () => ({ 'X-User-Token': 'test' }),
  },
}))

type Reply = { ok: boolean; status?: number; body?: unknown } | Error

const originalFetch = global.fetch
let getReplies: Reply[]
let putReply: Reply
let putBodies: unknown[]

const defaults = { schedule_day_before: true, schedule_same_day: true, schedule_email: false }

beforeEach(() => {
  getReplies = [{ ok: true, body: defaults }]
  putReply = { ok: true, body: { ...defaults, schedule_email: true } }
  putBodies = []
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    expect(String(input)).toBe('/api/notification-settings')
    let reply: Reply
    if (init?.method === 'PUT') {
      putBodies.push(JSON.parse(String(init.body)))
      reply = putReply
    } else {
      reply = getReplies.length > 1 ? getReplies.shift()! : getReplies[0]
    }
    if (reply instanceof Error) throw reply
    return { ok: reply.ok, status: reply.status ?? (reply.ok ? 200 : 500), json: async () => reply.body } as Response
  })
})

afterEach(() => {
  global.fetch = originalFetch
})

const sw = (name: RegExp) => screen.findByRole('switch', { name })

describe('NotificationSettingsCard', () => {
  it('初期値（前日・当日の朝はオン、メールはオフ）を表示する', async () => {
    render(<NotificationSettingsCard />)
    expect(await sw(/前日に知らせる/)).toBeChecked()
    expect(await sw(/当日の朝に知らせる/)).toBeChecked()
    expect(await sw(/メールでも受け取る/)).not.toBeChecked()
    // メールは認証済みのときだけ届くことを、スイッチの説明として読み上げる
    expect(await sw(/メールでも受け取る/)).toHaveAccessibleDescription(/メールアドレスの認証が済んでいるときだけ/)
  })

  it('切り替えた時点で3つまとめて保存し、保存できたことを表示する', async () => {
    render(<NotificationSettingsCard />)
    fireEvent.click(await sw(/メールでも受け取る/))

    expect(await screen.findByText('メールでの通知をオンにしました')).toBeInTheDocument()
    expect(putBodies).toEqual([{ schedule_day_before: true, schedule_same_day: true, schedule_email: true }])
    expect(await sw(/メールでも受け取る/)).toBeChecked()
  })

  it('サーバーが返した値で表示する（送った値と違えば、サーバーの値に合わせる）', async () => {
    // オフにして送ったが、サーバーはオンのまま返した（#3064 の不具合のような場合）
    putReply = { ok: true, body: defaults }
    render(<NotificationSettingsCard />)
    fireEvent.click(await sw(/前日に知らせる/))

    expect(await screen.findByText('前日の通知をオンにしました')).toBeInTheDocument()
    expect(putBodies).toEqual([{ schedule_day_before: false, schedule_same_day: true, schedule_email: false }])
    expect(await sw(/前日に知らせる/)).toBeChecked()
  })

  it('オフにしたら、オフにしたことを表示する', async () => {
    putReply = { ok: true, body: { ...defaults, schedule_same_day: false } }
    render(<NotificationSettingsCard />)
    fireEvent.click(await sw(/当日の朝に知らせる/))

    expect(await screen.findByText('当日の朝の通知をオフにしました')).toBeInTheDocument()
    expect(putBodies).toEqual([{ schedule_day_before: true, schedule_same_day: false, schedule_email: false }])
    expect(await sw(/当日の朝に知らせる/)).not.toBeChecked()
  })

  it('保存に失敗したら、今の値を取り直して表示する（決め打ちで戻さない）', async () => {
    putReply = { ok: false, status: 500, body: {} }
    // 応答は失敗したが、実際には保存されていた
    getReplies = [
      { ok: true, body: defaults },
      { ok: true, body: { ...defaults, schedule_day_before: false } },
    ]
    render(<NotificationSettingsCard />)
    fireEvent.click(await sw(/前日に知らせる/))

    expect(await screen.findByText(/保存できたか確認できませんでした/)).toBeInTheDocument()
    await waitFor(async () => expect(await sw(/前日に知らせる/)).not.toBeChecked())
    expect(screen.queryByText(/オフにしました/)).not.toBeInTheDocument()
  })

  it('保存も取り直しも失敗したら、スイッチを出さない', async () => {
    putReply = new Error('network')
    getReplies = [{ ok: true, body: defaults }, new Error('network')]
    render(<NotificationSettingsCard />)
    fireEvent.click(await sw(/前日に知らせる/))

    expect(await screen.findByText(/設定の取得に失敗しました/)).toBeInTheDocument()
    expect(screen.queryByRole('switch')).not.toBeInTheDocument()
  })

  it('取得に失敗したら、スイッチを出さずに再読み込みを促す', async () => {
    getReplies = [{ ok: false, status: 500, body: {} }]
    render(<NotificationSettingsCard />)

    expect(await screen.findByText(/設定の取得に失敗しました/)).toBeInTheDocument()
    expect(screen.queryByRole('switch')).not.toBeInTheDocument()
  })

  it('保存中は二重に操作できない', async () => {
    let resolvePut: (r: Response) => void = () => {}
    global.fetch = jest.fn().mockImplementation(async (_input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === 'PUT') return new Promise<Response>((r) => (resolvePut = r))
      return { ok: true, status: 200, json: async () => defaults } as Response
    })
    render(<NotificationSettingsCard />)
    fireEvent.click(await sw(/前日に知らせる/))

    await waitFor(async () => expect(await sw(/当日の朝に知らせる/)).toBeDisabled())
    resolvePut({ ok: true, status: 200, json: async () => ({ ...defaults, schedule_day_before: false }) } as Response)
    await waitFor(async () => expect(await sw(/当日の朝に知らせる/)).toBeEnabled())
  })
})

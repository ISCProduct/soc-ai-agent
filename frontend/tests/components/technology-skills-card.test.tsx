/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { TechnologySkillsCard } from '@/components/profile/TechnologySkillsCard'
import { TECHNOLOGY_LEVELS } from '@/lib/technologies'

jest.mock('@/lib/auth', () => ({
  authService: {
    getUserFetchHeaders: () => ({}),
  },
}))

type Reply = { ok: boolean; status?: number; body?: unknown }

const originalFetch = global.fetch
let mineReplies: Reply[]
let putReply: Reply
let putBodies: unknown[]
let searchQueries: string[]
let searchFails: (q: string) => boolean

function respond(reply: Reply): Response {
  return {
    ok: reply.ok,
    status: reply.status ?? (reply.ok ? 200 : 500),
    json: async () => reply.body,
  } as Response
}

beforeEach(() => {
  mineReplies = [{ ok: true, body: { items: [] } }]
  putReply = { ok: true, body: { items: [] } }
  putBodies = []
  searchQueries = []
  searchFails = () => false
  global.fetch = jest.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (url.startsWith('/api/bff/technologies?')) {
      const q = new URL(url, 'http://x').searchParams.get('q') ?? ''
      searchQueries.push(q)
      if (searchFails(q)) return respond({ ok: false, status: 500 })
      return respond({
        ok: true,
        body: {
          items: [
            { id: 7, name: 'Go', category: 'language' },
            { id: 40, name: 'MySQL', category: 'database' },
          ],
        },
      })
    }
    expect(url).toBe('/api/bff/users/me/technologies')
    if (init?.method === 'PUT') {
      putBodies.push(JSON.parse(String(init.body)))
      return respond(putReply)
    }
    return respond(mineReplies.length > 1 ? mineReplies.shift()! : mineReplies[0])
  })
})

afterEach(() => {
  global.fetch = originalFetch
})

async function addTechnology(name: string) {
  const input = await screen.findByRole('combobox', { name: '技術を追加' })
  fireEvent.change(input, { target: { value: name.slice(0, 2) } })
  fireEvent.click(await screen.findByRole('option', { name: new RegExp(`^${name}`) }))
}

describe('TechnologySkillsCard', () => {
  it('登録済みの技術とレベルを文字で表示する', async () => {
    mineReplies = [{ ok: true, body: { items: [{ technology_id: 7, name: 'Go', category: 'language', level: 2 }] } }]
    render(<TechnologySkillsCard />)
    const group = await screen.findByRole('radiogroup', { name: 'Goのレベル' })
    expect(within(group).getByRole('radio', { name: '2: 自分で作品を作れる' })).toBeChecked()
    expect(screen.getByText('言語')).toBeInTheDocument()
  })

  it('レベルの目安を定義の文言どおりに出す', async () => {
    render(<TechnologySkillsCard />)
    for (const l of TECHNOLOGY_LEVELS) {
      expect(await screen.findByText(`レベル${l.level}「${l.label}」: ${l.description}`)).toBeInTheDocument()
    }
  })

  it('未登録なら次の操作を案内する', async () => {
    render(<TechnologySkillsCard />)
    expect(await screen.findByText(/まだ技術を登録していません/)).toBeInTheDocument()
  })

  it('取得に失敗したら再読み込みで取り直せる', async () => {
    mineReplies = [{ ok: false, status: 500 }, { ok: true, body: { items: [] } }]
    render(<TechnologySkillsCard />)
    fireEvent.click(await screen.findByRole('button', { name: '再読み込み' }))
    expect(await screen.findByText(/まだ技術を登録していません/)).toBeInTheDocument()
  })

  it('マスターから選んだ技術は、レベルを選ぶまで保存しない', async () => {
    render(<TechnologySkillsCard />)
    await addTechnology('Go')
    expect(await screen.findByRole('radiogroup', { name: 'Goのレベル' })).toBeInTheDocument()
    expect(searchQueries).toContain('Go')

    fireEvent.click(screen.getByRole('button', { name: '技術を保存' }))
    expect(await screen.findByText(/レベルを選んでいない技術があります/)).toBeInTheDocument()
    expect(screen.getByText('レベルを選んでください')).toBeInTheDocument()
    expect(putBodies).toEqual([])
  })

  it('レベルを選んで保存すると、技術IDとレベルだけを送る', async () => {
    putReply = { ok: true, body: { items: [{ technology_id: 7, name: 'Go', category: 'language', level: 3 }] } }
    render(<TechnologySkillsCard />)
    await addTechnology('Go')
    fireEvent.click(await screen.findByRole('radio', { name: '3: 人に教えられる・実務で使った' }))
    fireEvent.click(screen.getByRole('button', { name: '技術を保存' }))

    expect(await screen.findByText('技術を保存しました')).toBeInTheDocument()
    expect(putBodies).toEqual([[{ technology_id: 7, level: 3 }]])
  })

  it('登録済みの技術は候補に出さない', async () => {
    mineReplies = [{ ok: true, body: { items: [{ technology_id: 7, name: 'Go', category: 'language', level: 1 }] } }]
    render(<TechnologySkillsCard />)
    const input = await screen.findByRole('combobox', { name: '技術を追加' })
    fireEvent.change(input, { target: { value: 'My' } })
    expect(await screen.findByRole('option', { name: /^MySQL/ })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: /^Go/ })).not.toBeInTheDocument()
  })

  it('外した技術は保存で消える', async () => {
    mineReplies = [{ ok: true, body: { items: [{ technology_id: 7, name: 'Go', category: 'language', level: 1 }] } }]
    render(<TechnologySkillsCard />)
    fireEvent.click(await screen.findByRole('button', { name: 'Goを一覧から外す' }))
    fireEvent.click(screen.getByRole('button', { name: '技術を保存' }))
    await screen.findByText('技術を保存しました')
    expect(putBodies).toEqual([[]])
  })

  it('入力の誤り（422）はサーバーの文言を出す', async () => {
    mineReplies = [{ ok: true, body: { items: [{ technology_id: 7, name: 'Go', category: 'language', level: 1 }] } }]
    putReply = { ok: false, status: 422, body: { error: '登録できない技術が含まれています' } }
    render(<TechnologySkillsCard />)
    fireEvent.click(await screen.findByRole('button', { name: '技術を保存' }))
    expect(await screen.findByText('登録できない技術が含まれています')).toBeInTheDocument()
  })

  it('それ以外の失敗は汎用の文言を出す', async () => {
    mineReplies = [{ ok: true, body: { items: [{ technology_id: 7, name: 'Go', category: 'language', level: 1 }] } }]
    putReply = { ok: false, status: 500, body: { error: 'internal detail' } }
    render(<TechnologySkillsCard />)
    fireEvent.click(await screen.findByRole('button', { name: '技術を保存' }))
    await waitFor(() => expect(screen.getByText(/保存できませんでした/)).toBeInTheDocument())
    expect(screen.queryByText('internal detail')).not.toBeInTheDocument()
  })

  it('候補の取得に失敗したら、前の候補を残さず失敗を伝える', async () => {
    searchFails = (q) => q === 'Py'
    render(<TechnologySkillsCard />)
    const input = await screen.findByRole('combobox', { name: '技術を追加' })
    fireEvent.change(input, { target: { value: 'Go' } })
    expect(await screen.findByRole('option', { name: /^Go/ })).toBeInTheDocument()
    fireEvent.change(input, { target: { value: 'Py' } })
    expect(await screen.findByText(/候補を取得できませんでした/)).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: /^Go/ })).not.toBeInTheDocument()
  })

  it('保存中は一覧を変えられない（応答で上書きされて消えるため）', async () => {
    mineReplies = [{ ok: true, body: { items: [{ technology_id: 7, name: 'Go', category: 'language', level: 1 }] } }]
    let finish: (r: Response) => void = () => {}
    render(<TechnologySkillsCard />)
    await screen.findByRole('radiogroup', { name: 'Goのレベル' })
    ;(global.fetch as jest.Mock).mockImplementationOnce(() => new Promise<Response>((resolve) => { finish = resolve }))
    fireEvent.click(screen.getByRole('button', { name: '技術を保存' }))

    expect(await screen.findByRole('button', { name: '保存中...' })).toBeDisabled()
    expect(screen.getByRole('radio', { name: '2: 自分で作品を作れる' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Goを一覧から外す' })).toBeDisabled()
    expect(screen.getByRole('combobox', { name: '技術を追加' })).toBeDisabled()

    finish(respond({ ok: true, body: { items: [{ technology_id: 7, name: 'Go', category: 'language', level: 1 }] } }))
    expect(await screen.findByText('技術を保存しました')).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: '2: 自分で作品を作れる' })).not.toBeDisabled()
  })

  it('別名で見つけた候補（golang → Go）も消さずに出す', async () => {
    render(<TechnologySkillsCard />)
    const input = await screen.findByRole('combobox', { name: '技術を追加' })
    fireEvent.change(input, { target: { value: 'golang' } })
    expect(await screen.findByRole('option', { name: /^Go/ })).toBeInTheDocument()
    expect(searchQueries).toContain('golang')
  })
})

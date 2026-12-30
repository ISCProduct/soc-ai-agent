/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, renderHook, screen, waitFor, within } from '@testing-library/react'
import { OrganizationSchoolsSection, useOrganizationSchools, type OrganizationSchool } from '@/components/admin/OrganizationSchoolsSection'
import EditPage from '@/app/admin/organizations/[id]/edit/page-content'

// SOCAIAGENT-984: 学園の編集画面の「学校」欄（一覧・追加・名前の変更）。SAML の列は SOCAIAGENT-990 で削除

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ is_admin: true }),
    getAdminFetchHeaders: () => ({ 'X-Admin-Email': 'a@example.com' }),
  },
}))

let platform = true
jest.mock('@/lib/admin/use-require-platform-admin', () => ({
  useRequirePlatformAdmin: () => platform,
}))
const push = jest.fn()
jest.mock('next/navigation', () => ({
  useRouter: () => ({ push, replace: jest.fn() }),
  useParams: () => ({ id: '7' }),
}))

const A: OrganizationSchool = {
  id: 3,
  organization_id: 7,
  name: '情報科学専門学校',
  status: 'active',
  interview_video_retention_days: 90,
}
const B: OrganizationSchool = {
  id: 4,
  organization_id: 7,
  name: '横浜デジタルアーツ専門学校',
  status: 'inactive',
  interview_video_retention_days: null,
}

type Reply = { ok: boolean; status: number; json: () => Promise<unknown> }
const reply = (status: number, body: unknown): Promise<Reply> =>
  Promise.resolve({ ok: status < 400, status, json: async () => body })

const originalFetch = global.fetch
let fetchMock: jest.Mock

function mockFetch(handler: (url: string, init?: RequestInit) => Promise<Reply>) {
  fetchMock = jest.fn(handler)
  global.fetch = fetchMock as unknown as typeof fetch
}

function listWith(schools: OrganizationSchool[]) {
  return (url: string, init?: RequestInit) => {
    if (!init?.method || init.method === 'GET') return reply(200, { schools, total: schools.length })
    throw new Error(`unexpected ${init.method} ${url}`)
  }
}

// 追加は一覧を読み終えるまで押せないので、読み終えてから押す
async function openAddDialog() {
  await screen.findByRole('heading', { name: /^学校（\d+校）$/ })
  fireEvent.click(screen.getByRole('button', { name: '＋ 学校を追加' }))
}

function renderSection() {
  return render(<OrganizationSchoolsSection organizationId="7" organizationName="情報科学学園" />)
}

beforeEach(() => {
  platform = true
  push.mockClear()
})

afterEach(() => {
  global.fetch = originalFetch
})

describe('学校の一覧', () => {
  it('学園で絞って読み、名前・状態・保持期間を出す（SAML の列・設定への導線は出さない）', async () => {
    mockFetch(listWith([A, B]))
    renderSection()
    expect(await screen.findByRole('heading', { name: '学校（2校）' })).toBeInTheDocument()
    expect(fetchMock.mock.calls[0][0]).toBe('/api/admin/schools?organization_id=7&limit=100')

    const rowA = screen.getByRole('row', { name: /情報科学専門学校/ })
    expect(within(rowA).getByText('● 有効')).toBeInTheDocument()
    expect(within(rowA).getByText('90日')).toBeInTheDocument()
    const rowB = screen.getByRole('row', { name: /横浜デジタルアーツ専門学校/ })
    expect(within(rowB).getByText('停止中')).toBeInTheDocument()
    expect(within(rowB).getByText('期限なし')).toBeInTheDocument()

    // SOCAIAGENT-990: 学校のアカウントでのログイン（SAML）の列と導線は無い
    expect(screen.queryByRole('columnheader', { name: '学校のアカウントでのログイン' })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /SAML/ })).not.toBeInTheDocument()
    expect(screen.queryByText(/SAML/)).not.toBeInTheDocument()
    expect(screen.queryByText('設定を開く →')).not.toBeInTheDocument()
  })

  it('読み込み中は骨組みを出し、追加を押させない', async () => {
    mockFetch(() => new Promise(() => {}))
    renderSection()
    expect(screen.getByRole('status', { name: '学校を読み込み中' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '＋ 学校を追加' })).toBeDisabled()
  })

  it('0件なら理由と最初の1手を出す', async () => {
    mockFetch(listWith([]))
    renderSection()
    expect(await screen.findByText('この学園にはまだ学校がありません')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '最初の学校を追加' }))
    expect(await screen.findByRole('dialog', { name: '学校を追加' })).toBeInTheDocument()
  })

  it('読み込みに失敗したら理由と再読み込みを出し、そのあいだは追加を押させない', async () => {
    let calls = 0
    mockFetch(() => (++calls === 1 ? Promise.reject(new TypeError('Failed to fetch')) : reply(200, { schools: [A] })))
    renderSection()
    expect(await screen.findByText('学校の一覧を読み込めませんでした')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '＋ 学校を追加' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: '学校の一覧を再読み込み' }))
    expect(await screen.findByText('情報科学専門学校')).toBeInTheDocument()
  })

  it('後から届いた古い応答で、新しい一覧を上書きしない', async () => {
    const resolvers: ((r: Reply) => void)[] = []
    mockFetch(() => new Promise<Reply>((resolve) => resolvers.push(resolve)))
    const { result } = renderHook(() => useOrganizationSchools('7'))
    // 1回目（マウント時）の応答が届く前に読み直す。新しい2回目を先に、古い1回目を後に返す
    act(() => result.current.reload())
    await act(async () => resolvers[1]({ ok: true, status: 200, json: async () => ({ schools: [B] }) }))
    await act(async () => resolvers[0]({ ok: true, status: 200, json: async () => ({ schools: [A] }) }))
    expect(result.current.state).toEqual({ kind: 'ready', schools: [B] })
  })
})

describe('学校の追加', () => {
  it('名前を入れて追加すると、学園に登録して一覧に足し、完了を知らせる', async () => {
    mockFetch((url, init) => {
      if (init?.method === 'POST') return reply(201, { id: 9, organization_id: 7, name: '新しい専門学校', status: 'active', interview_video_retention_days: 90 })
      return listWith([A])(url, init)
    })
    renderSection()
    await openAddDialog()
    const dialog = await screen.findByRole('dialog', { name: '学校を追加' })
    expect(within(dialog).getByLabelText('学園')).toHaveValue('情報科学学園')
    fireEvent.change(within(dialog).getByRole('textbox', { name: '学校名' }), { target: { value: '  新しい専門学校 ' } })
    fireEvent.click(within(dialog).getByRole('button', { name: '学校を追加' }))

    expect(await screen.findByText('「新しい専門学校」を追加しました')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    const post = fetchMock.mock.calls.find(([, init]) => init?.method === 'POST')
    expect(post?.[0]).toBe('/api/admin/schools')
    expect(JSON.parse(String(post?.[1]?.body))).toEqual({ organization_id: 7, name: '新しい専門学校' })
    expect(screen.getByRole('row', { name: /新しい専門学校/ })).toBeInTheDocument()
    // 追加後の通知に SAML の案内を出さない（SOCAIAGENT-990）
    expect(screen.queryByText(/SAML/)).not.toBeInTheDocument()
    expect(screen.getByRole('heading', { name: '学校（2校）' })).toBeInTheDocument()
  })

  it('名前が空白だけなら送らずに欄の下に理由を出す', async () => {
    mockFetch(listWith([A]))
    renderSection()
    await openAddDialog()
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByRole('textbox', { name: '学校名' }), { target: { value: '   ' } })
    fireEvent.click(within(dialog).getByRole('button', { name: '学校を追加' }))
    expect(await within(dialog).findByText('学校名を入力してください。')).toBeInTheDocument()
    expect(fetchMock.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(false)
  })

  it('同じ学園に同名校があれば（409）、Backend の理由を欄の下に出し、入力値を残す', async () => {
    mockFetch((url, init) =>
      init?.method === 'POST' ? reply(409, { error: 'この学園には同じ名前の学校がすでにあります' }) : listWith([A])(url, init)
    )
    renderSection()
    await openAddDialog()
    const dialog = await screen.findByRole('dialog')
    const input = within(dialog).getByRole('textbox', { name: '学校名' })
    fireEvent.change(input, { target: { value: '情報科学 専門学校' } })
    fireEvent.click(within(dialog).getByRole('button', { name: '学校を追加' }))
    expect(await within(dialog).findByText('この学園には同じ名前の学校がすでにあります')).toBeInTheDocument()
    expect(input).toHaveValue('情報科学 専門学校')
    expect(input).toHaveAttribute('aria-invalid', 'true')
    // ダイアログの裏の一覧は aria-hidden になる。見出し行 + 既存の1校のまま（足していない）
    expect(screen.getAllByRole('row', { hidden: true })).toHaveLength(2)
  })

  it('通信の失敗はダイアログを閉じずに理由を出し、入力値を残して再送できる', async () => {
    let posts = 0
    mockFetch((url, init) => {
      if (init?.method === 'POST') {
        posts++
        return posts === 1 ? Promise.reject(new TypeError('Failed to fetch')) : reply(201, { id: 9, organization_id: 7, name: 'C校', status: 'active', interview_video_retention_days: 90 })
      }
      return listWith([A])(url, init)
    })
    renderSection()
    await openAddDialog()
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByRole('textbox', { name: '学校名' }), { target: { value: 'C校' } })
    fireEvent.click(within(dialog).getByRole('button', { name: '学校を追加' }))
    expect(await within(dialog).findByText('学校を追加できませんでした')).toBeInTheDocument()
    expect(within(dialog).getByRole('textbox', { name: '学校名' })).toHaveValue('C校')
    fireEvent.click(within(dialog).getByRole('button', { name: 'もう一度追加する' }))
    expect(await screen.findByText('「C校」を追加しました')).toBeInTheDocument()
  })

  it('保存中は二重に送れない', async () => {
    mockFetch((url, init) => (init?.method === 'POST' ? new Promise(() => {}) : listWith([A])(url, init)))
    renderSection()
    await openAddDialog()
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByRole('textbox', { name: '学校名' }), { target: { value: 'C校' } })
    fireEvent.click(within(dialog).getByRole('button', { name: '学校を追加' }))
    expect(await within(dialog).findByRole('button', { name: '追加しています…' })).toBeDisabled()
    expect(within(dialog).getByRole('textbox', { name: '学校名' })).toBeDisabled()
  })
})

describe('学校の名前の変更', () => {
  it('編集ダイアログで名前を変えると PUT し、一覧の行を更新する', async () => {
    mockFetch((url, init) =>
      init?.method === 'PUT' ? reply(200, { ...A, name: '情報科学専門学校 本校' }) : listWith([A])(url, init)
    )
    renderSection()
    fireEvent.click(await screen.findByRole('button', { name: '情報科学専門学校 を編集' }))
    const dialog = await screen.findByRole('dialog', { name: '学校を編集' })
    const input = within(dialog).getByRole('textbox', { name: '学校名' })
    expect(input).toHaveValue('情報科学専門学校')
    fireEvent.change(input, { target: { value: '情報科学専門学校 本校' } })
    fireEvent.click(within(dialog).getByRole('button', { name: '保存する' }))

    expect(await screen.findByText('「情報科学専門学校 本校」に名前を変えました')).toBeInTheDocument()
    const put = fetchMock.mock.calls.find(([, init]) => init?.method === 'PUT')
    expect(put?.[0]).toBe('/api/admin/schools/3')
    expect(JSON.parse(String(put?.[1]?.body))).toEqual({ name: '情報科学専門学校 本校' })
    expect(screen.getByRole('row', { name: /情報科学専門学校 本校/ })).toBeInTheDocument()
  })

  it('名前変更の 409 も欄の下に出す', async () => {
    mockFetch((url, init) =>
      init?.method === 'PUT' ? reply(409, { error: 'この学園には同じ名前の学校がすでにあります' }) : listWith([A, B])(url, init)
    )
    renderSection()
    fireEvent.click(await screen.findByRole('button', { name: '横浜デジタルアーツ専門学校 を編集' }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByRole('textbox', { name: '学校名' }), { target: { value: '情報科学専門学校' } })
    fireEvent.click(within(dialog).getByRole('button', { name: '保存する' }))
    expect(await within(dialog).findByText('この学園には同じ名前の学校がすでにあります')).toBeInTheDocument()
  })
})

describe('学園の編集画面', () => {
  const ORG = { id: 7, name: '情報科学学園', slug: 'isc', status: 'active', plan: 'standard' }

  it('システム管理者には学園の情報の下に学校の欄を出す', async () => {
    mockFetch((url) => (url.startsWith('/api/admin/organizations/') ? reply(200, ORG) : reply(200, { schools: [A] })))
    render(<EditPage />)
    expect(await screen.findByRole('heading', { name: '学校（1校）' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: '学園の情報' })).toBeInTheDocument()
    expect(fetchMock.mock.calls.map(([url]) => url)).toContain('/api/admin/schools?organization_id=7&limit=100')
  })

  it('システム管理者でなければ（担当校のある管理者・職員）、学校の欄を出さず一覧も読まない', async () => {
    platform = false
    mockFetch(() => reply(200, ORG))
    render(<EditPage />)
    await waitFor(() => expect(screen.queryByRole('heading', { name: /学校/ })).not.toBeInTheDocument())
    expect(fetchMock).not.toHaveBeenCalled()
  })
})

// SOCAIAGENT-989: 学校のメールのドメインと契約（システム管理者のみ）
describe('学校のメールのドメインと契約', () => {
  const C: OrganizationSchool = {
    ...A,
    email_domains: ['a1.example.ac.jp'],
    plan: 'standard',
    contract_start_date: '2027-04-01',
    contract_end_date: '2028-03-31',
  }

  async function openEdit(school: OrganizationSchool) {
    renderSection()
    fireEvent.click(await screen.findByRole('button', { name: `${school.name} を編集` }))
    return screen.findByRole('dialog', { name: '学校を編集' })
  }

  it('一覧に契約プランを出し、空は「学園を継承」と出す', async () => {
    mockFetch(listWith([C, B]))
    renderSection()
    const rowC = (await screen.findAllByRole('row', { name: /情報科学専門学校/ }))[0]
    expect(within(rowC).getByText('Standard（2028-03-31 まで）')).toBeInTheDocument()
    const rowB = screen.getByRole('row', { name: /横浜デジタルアーツ専門学校/ })
    expect(within(rowB).getByText('学園を継承')).toBeInTheDocument()
  })

  it('編集ダイアログに今の値を出し、契約が空なら「学園を継承」を選んだ状態にする', async () => {
    mockFetch(listWith([B]))
    const dialog = await openEdit(B)
    expect(within(dialog).getByLabelText(/メールのドメイン/)).toHaveValue('')
    expect(within(dialog).getByRole('combobox', { name: '契約プラン' })).toHaveTextContent('学園を継承')
    expect(within(dialog).getByLabelText('契約開始日')).toHaveValue('')
  })

  it('変えた項目だけを PUT し、一覧の行を更新する', async () => {
    mockFetch((url, init) =>
      init?.method === 'PUT'
        ? reply(200, { ...A, email_domains: ['a1.example.ac.jp'], plan: 'pro', contract_start_date: null, contract_end_date: '2028-03-31' })
        : listWith([A])(url, init)
    )
    const dialog = await openEdit(A)
    fireEvent.change(within(dialog).getByLabelText(/メールのドメイン/), { target: { value: 'A1.example.ac.jp, a1.example.ac.jp' } })
    fireEvent.mouseDown(within(dialog).getByRole('combobox', { name: '契約プラン' }))
    fireEvent.click(await screen.findByRole('option', { name: 'Pro' }))
    fireEvent.change(within(dialog).getByLabelText('契約終了日'), { target: { value: '2028-03-31' } })
    fireEvent.click(within(dialog).getByRole('button', { name: '保存する' }))

    expect(await screen.findByText('「情報科学専門学校」の設定を保存しました')).toBeInTheDocument()
    const put = fetchMock.mock.calls.find(([, init]) => init?.method === 'PUT')
    expect(put?.[0]).toBe('/api/admin/schools/3')
    // 名前・契約開始日は変えていないので送らない
    expect(JSON.parse(String(put?.[1]?.body))).toEqual({
      email_domains: ['a1.example.ac.jp'],
      plan: 'pro',
      contract_end_date: '2028-03-31',
    })
    expect(within(screen.getByRole('row', { name: /情報科学専門学校/ })).getByText('Pro（2028-03-31 まで）')).toBeInTheDocument()
  })

  it('契約プランを「学園を継承」に戻すと plan に null を送る', async () => {
    mockFetch((url, init) => (init?.method === 'PUT' ? reply(200, { ...C, plan: null }) : listWith([C])(url, init)))
    const dialog = await openEdit(C)
    fireEvent.mouseDown(within(dialog).getByRole('combobox', { name: '契約プラン' }))
    fireEvent.click(await screen.findByRole('option', { name: '学園を継承' }))
    fireEvent.click(within(dialog).getByRole('button', { name: '保存する' }))
    await screen.findByText('「情報科学専門学校」の設定を保存しました')
    const put = fetchMock.mock.calls.find(([, init]) => init?.method === 'PUT')
    expect(JSON.parse(String(put?.[1]?.body))).toEqual({ plan: null })
  })

  it('ドメインが別の学園と重なる（409）理由をダイアログに出し、入力値を残す', async () => {
    mockFetch((url, init) =>
      init?.method === 'PUT' ? reply(409, { error: 'このドメインは別の学園で使われています: b.example.ac.jp' }) : listWith([A])(url, init)
    )
    const dialog = await openEdit(A)
    fireEvent.change(within(dialog).getByLabelText(/メールのドメイン/), { target: { value: 'b.example.ac.jp' } })
    fireEvent.click(within(dialog).getByRole('button', { name: '保存する' }))
    expect(await within(dialog).findByText(/別の学園で使われています: b.example.ac.jp/)).toBeInTheDocument()
    expect(within(dialog).getByLabelText(/メールのドメイン/)).toHaveValue('b.example.ac.jp')
  })

  it('何も変えずに保存したら送らず閉じる', async () => {
    mockFetch(listWith([C]))
    const dialog = await openEdit(C)
    fireEvent.click(within(dialog).getByRole('button', { name: '保存する' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(fetchMock.mock.calls.every(([, init]) => !init?.method || init.method === 'GET')).toBe(true)
  })

  it('追加のダイアログには契約の欄を出さない（追加後に編集で設定する）', async () => {
    mockFetch(listWith([A]))
    renderSection()
    await openAddDialog()
    const dialog = await screen.findByRole('dialog', { name: '学校を追加' })
    expect(within(dialog).queryByLabelText('契約開始日')).not.toBeInTheDocument()
  })
})

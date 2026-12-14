/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/school-saml/page-content'
import type { AdminSchoolAccess } from '@/lib/admin/school-access'

const replace = jest.fn()
// 本物と同じく、描画のたびに同じ router を返す（毎回別物だと学校の一覧を読み直して選択が戻る）
const mockRouter = { replace }
jest.mock('next/navigation', () => ({ useRouter: () => mockRouter }))

let storedUser: { is_admin?: boolean; is_staff?: boolean; email?: string } = { is_admin: true }
jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => storedUser,
    getAdminFetchHeaders: () => ({}),
  },
}))

let access: AdminSchoolAccess = { restricted: true, schools: [] }
jest.mock('@/lib/admin/school-access', () => ({
  getAdminSchoolAccess: async () => access,
}))

const SCHOOL = { id: 7, organization_id: 3, name: '情報科学専門学校', status: 'active' }
const CONFIG = {
  status: 'disabled',
  idp_metadata_xml: '',
  idp_display_name: '',
  attr_email: '',
  attr_name: '',
  attr_affiliation: '',
  student_values: 'student',
  allowed_email_domains: 'st.example.ac.jp',
  sp: { entity_id: 'https://sp.test/7', acs_url: 'https://sp.test/7/acs', metadata_url: 'https://sp.test/7/metadata' },
}

const originalFetch = global.fetch

beforeEach(() => {
  replace.mockClear()
  global.fetch = jest.fn().mockResolvedValue({ ok: true, json: async () => CONFIG })
})

afterEach(() => {
  global.fetch = originalFetch
})

test('職員は設定できないので管理メニューへ戻す', async () => {
  storedUser = { is_admin: false, is_staff: true }
  access = { restricted: true, schools: [SCHOOL] }
  render(<PageContent />)
  await waitFor(() => expect(replace).toHaveBeenCalledWith('/admin'))
  expect(global.fetch).not.toHaveBeenCalled()
})

test('学校の管理者は担当校を設定できるが、許すドメインは変えられない', async () => {
  storedUser = { is_admin: true }
  access = { restricted: true, schools: [SCHOOL] }
  render(<PageContent />)
  const domains = await screen.findByLabelText('ログインを許すメールのドメイン（カンマ区切り）')
  expect(domains).toBeDisabled()
  expect(domains).toHaveValue('st.example.ac.jp')
  expect(screen.getByText(/ドメインはシステム管理者だけが変更できます/)).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'この設定で保存する' })).toBeEnabled()
  expect(replace).not.toHaveBeenCalled()
})

test('システム管理者は許すドメインを変えられる', async () => {
  storedUser = { is_admin: true }
  access = { restricted: false, schools: [SCHOOL] }
  render(<PageContent />)
  const domains = await screen.findByLabelText('ログインを許すメールのドメイン（カンマ区切り）')
  expect(domains).toBeEnabled()
})

test('担当校が無い学校の管理者には、割り当てを依頼するよう案内する', async () => {
  storedUser = { is_admin: true }
  access = { restricted: true, schools: [] }
  render(<PageContent />)
  expect(await screen.findByText(/担当している学校がありません/)).toBeInTheDocument()
})

const SP = { entity_id: 'sp', acs_url: 'https://example.com/acs', metadata_url: 'https://example.com/md' }

function config(xml: string) {
  return {
    status: 'testing',
    idp_metadata_xml: xml,
    idp_display_name: '',
    attr_email: '',
    attr_name: '',
    attr_affiliation: '',
    student_values: 'student',
    allowed_email_domains: '',
    sp: SP,
  }
}

function ok(body: unknown) {
  return Promise.resolve({ ok: true, status: 200, json: async () => body })
}


async function switchTo(name: string) {
  fireEvent.mouseDown(screen.getByRole('combobox', { name: '学校' }))
  fireEvent.click(within(await screen.findByRole('listbox')).getByRole('option', { name }))
}

describe('学校のアカウントでのログインの設定画面（SOCAIAGENT-858）', () => {
  beforeEach(() => {
    storedUser = { is_admin: true }
    access = {
      restricted: false,
      schools: [
        { ...SCHOOL, id: 1, name: 'A校' },
        { ...SCHOOL, id: 2, name: 'B校' },
      ],
    }
  })

  it('学校を切り替えて設定の読み込みに失敗したら、前の学校の設定を出さない', async () => {
    global.fetch = jest.fn().mockImplementation((url: string) =>
      url.includes('/schools/1/') ? ok(config('<A/>')) : Promise.reject(new TypeError('Failed to fetch'))
    ) as unknown as typeof fetch
    render(<PageContent />)
    expect(await screen.findByDisplayValue('<A/>')).toBeInTheDocument()
    await switchTo('B校')
    expect(await screen.findByText(/この学校の設定を読み込めませんでした/)).toBeInTheDocument()
    expect(screen.queryByDisplayValue('<A/>')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'この設定で保存する' })).not.toBeInTheDocument()
  })

  it('保存しているあいだは学校を切り替えられない', async () => {
    global.fetch = jest.fn().mockImplementation((_url: string, init?: RequestInit) =>
      init?.method === 'PUT' ? new Promise(() => {}) : ok(config('<A/>'))
    ) as unknown as typeof fetch
    render(<PageContent />)
    await screen.findByDisplayValue('<A/>')
    fireEvent.click(screen.getByRole('button', { name: 'この設定で保存する' }))
    await waitFor(() => expect(screen.getByRole('combobox', { name: '学校' })).toHaveAttribute('aria-disabled', 'true'))
  })

  it('ファイルを読んでいるあいだに学校を切り替えたら、読んだ XML を次の学校に入れない', async () => {
    global.fetch = jest.fn().mockImplementation((url: string) =>
      ok(config(url.includes('/schools/1/') ? '<A/>' : '<B/>'))
    ) as unknown as typeof fetch
    const { container } = render(<PageContent />)
    await screen.findByDisplayValue('<A/>')
    let finishRead: (text: string) => void = () => {}
    const file = { text: () => new Promise<string>((resolve) => (finishRead = resolve)) } as unknown as File
    fireEvent.change(container.querySelector('input[type="file"]') as HTMLInputElement, { target: { files: [file] } })
    await switchTo('B校')
    await screen.findByDisplayValue('<B/>')
    await act(async () => finishRead('<FromA/>'))
    expect(screen.queryByDisplayValue('<FromA/>')).not.toBeInTheDocument()
    expect(screen.getByDisplayValue('<B/>')).toBeInTheDocument()
  })
})

// SOCAIAGENT-984: 学園の編集画面の「設定を開く →」から ?school_id= で学校を選んで開く
describe('?school_id= で学校を選んで開く', () => {
  beforeEach(() => {
    storedUser = { is_admin: true }
    access = {
      restricted: true,
      schools: [
        { ...SCHOOL, id: 1, name: 'A校' },
        { ...SCHOOL, id: 2, name: 'B校' },
      ],
    }
  })
  afterEach(() => window.history.pushState({}, '', '/'))

  it('選べる学校の ID なら、その学校の設定を読む', async () => {
    window.history.pushState({}, '', '/admin/school-saml?school_id=2')
    render(<PageContent />)
    await waitFor(() => expect(global.fetch).toHaveBeenCalledWith('/api/admin/schools/2/saml', expect.anything()))
    expect(global.fetch).not.toHaveBeenCalledWith('/api/admin/schools/1/saml', expect.anything())
    expect(await screen.findByRole('combobox', { name: '学校' })).toHaveTextContent('B校')
  })

  it('プルダウンで学校を切り替えたら、URL の school_id も今の学校に置き換える（履歴は増やさない）', async () => {
    window.history.pushState({}, '', '/admin/school-saml?school_id=2')
    render(<PageContent />)
    await waitFor(() => expect(global.fetch).toHaveBeenCalledWith('/api/admin/schools/2/saml', expect.anything()))
    await switchTo('A校')
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/admin/school-saml?school_id=1', { scroll: false }))
  })

  it('担当外（選べない）学校の ID は無視して、先頭の学校を開く', async () => {
    window.history.pushState({}, '', '/admin/school-saml?school_id=99')
    render(<PageContent />)
    await waitFor(() => expect(global.fetch).toHaveBeenCalledWith('/api/admin/schools/1/saml', expect.anything()))
    expect(global.fetch).not.toHaveBeenCalledWith('/api/admin/schools/99/saml', expect.anything())
  })
})

// SOCAIAGENT-984: 学校が0件のときの案内。システム管理者には登録への導線、学校の管理者には依頼の案内だけ
describe('学校が0件のとき', () => {
  function orgsReply(total: number, first?: { id: number; name: string }) {
    global.fetch = jest.fn().mockImplementation((url: string) =>
      url.startsWith('/api/admin/organizations') ? ok({ organizations: first ? [first] : [], total }) : Promise.reject(new Error(url))
    ) as unknown as typeof fetch
  }

  beforeEach(() => {
    storedUser = { is_admin: true }
  })

  it('システム管理者で学園が1つなら、その学園の編集画面の学校の欄へ直接進める', async () => {
    access = { restricted: false, schools: [] }
    orgsReply(1, { id: 5, name: '情報科学学園' })
    render(<PageContent />)
    expect(await screen.findByRole('link', { name: '学校を登録する（情報科学学園）' })).toHaveAttribute(
      'href',
      '/admin/organizations/5/edit#schools'
    )
    expect(screen.getByText('✓ 学園を登録する（済み）')).toBeInTheDocument()
    expect(screen.getByText('まだ学校が登録されていません')).toBeInTheDocument()
  })

  it('システム管理者で学園が複数なら、学園の一覧へ進める', async () => {
    access = { restricted: false, schools: [] }
    orgsReply(2, { id: 5, name: '情報科学学園' })
    render(<PageContent />)
    await waitFor(() =>
      expect(screen.getByRole('link', { name: '学校を登録する' })).toHaveAttribute('href', '/admin/organizations')
    )
  })

  it('システム管理者で学園が0件なら、先に学園を登録する', async () => {
    access = { restricted: false, schools: [] }
    orgsReply(0)
    render(<PageContent />)
    expect(await screen.findByRole('link', { name: '学園を登録する' })).toHaveAttribute('href', '/admin/organizations/new')
    expect(screen.queryByText(/（済み）/)).not.toBeInTheDocument()
  })

  it('学校の管理者には依頼の案内だけを出し、登録のボタンは出さない', async () => {
    storedUser = { is_admin: true, email: 'taro@example.ac.jp' }
    access = { restricted: true, schools: [] }
    render(<PageContent />)
    expect(await screen.findByText('担当している学校がありません')).toBeInTheDocument()
    expect(screen.getByText(/システム管理者に依頼してください/)).toBeInTheDocument()
    expect(screen.getByText('あなたのメールアドレス（taro@example.ac.jp）')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /学校を登録する|学園を登録する/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /学校を登録する/ })).not.toBeInTheDocument()
    expect(global.fetch).not.toHaveBeenCalled()
  })
})

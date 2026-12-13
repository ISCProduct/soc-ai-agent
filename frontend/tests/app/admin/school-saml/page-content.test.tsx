/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import PageContent from '@/app/admin/school-saml/page-content'

// 本物と同じく、描画のたびに同じ router を返す
const mockRouter = { replace: jest.fn() }
jest.mock('next/navigation', () => ({ useRouter: () => mockRouter }))
jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, email: 'admin@example.com', is_admin: true }),
    getAdminFetchHeaders: () => ({}),
  },
}))
jest.mock('@/lib/admin/school-access', () => ({
  getAdminSchoolAccess: async () => ({
    restricted: false,
    schools: [
      { id: 1, name: 'A校' },
      { id: 2, name: 'B校' },
    ],
  }),
}))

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

const originalFetch = global.fetch

async function switchTo(name: string) {
  fireEvent.mouseDown(screen.getByRole('combobox', { name: '学校' }))
  fireEvent.click(within(await screen.findByRole('listbox')).getByRole('option', { name }))
}

describe('学校のアカウントでのログインの設定画面（SOCAIAGENT-858）', () => {
  afterEach(() => {
    global.fetch = originalFetch
    jest.restoreAllMocks()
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

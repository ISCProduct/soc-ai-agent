/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { LoginPage } from '@/components/auth/LoginPage'
import { samlErrorMessage } from '@/components/auth/SchoolLoginSection'
import { navigateTo } from '@/lib/navigation'

jest.mock('@/components/layout/StudentThemeToggle', () => ({ StudentThemeToggle: () => null }))
jest.mock('@/lib/navigation', () => ({ navigateTo: jest.fn() }))
const navigateToMock = navigateTo as jest.MockedFunction<typeof navigateTo>

function jsonResponse(status: number, body: unknown) {
  return { ok: status >= 200 && status < 300, status, json: async () => body }
}

describe('LoginPage の学校のアカウントでのログイン（SOCAIAGENT-858）', () => {
  afterEach(() => jest.restoreAllMocks())

  it('失敗の理由と問い合わせ番号を出す', () => {
    global.fetch = jest.fn() as unknown as typeof fetch
    render(<LoginPage onAuthSuccess={jest.fn()} loginErrorCode="saml_no_account" loginErrorRef="7F3A-21C0" />)
    expect(screen.getByText(/このシステムを使う登録がありません/)).toBeInTheDocument()
    expect(screen.getByText(/問い合わせ番号：7F3A-21C0/)).toBeInTheDocument()
  })

  it('知らない理由のコードは出さない（URL に好きな文を入れさせない）', () => {
    global.fetch = jest.fn() as unknown as typeof fetch
    render(<LoginPage onAuthSuccess={jest.fn()} loginErrorCode="<script>" />)
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('学校の URL から来て、その学校で使えるなら、一番上にボタンを出す', async () => {
    const fetchMock = jest.fn().mockResolvedValue(jsonResponse(200, { school_id: 7, idp_display_name: 'Microsoft アカウント' }))
    global.fetch = fetchMock as unknown as typeof fetch
    render(<LoginPage onAuthSuccess={jest.fn()} schoolId={7} />)
    expect(await screen.findByText(/学校のMicrosoft アカウントの画面に移ります/)).toBeInTheDocument()
    expect(fetchMock.mock.calls[0][0]).toBe('/api/auth/saml/7')
    expect(screen.getByRole('button', { name: '学校のアカウントでログイン' })).toBeInTheDocument()
  })

  it('学校の URL から来ても、その学校で使えなければボタンを出さない', async () => {
    const fetchMock = jest.fn().mockResolvedValue(jsonResponse(404, { error: 'not found' }))
    global.fetch = fetchMock as unknown as typeof fetch
    render(<LoginPage onAuthSuccess={jest.fn()} schoolId={7} />)
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(screen.queryByRole('button', { name: '学校のアカウントでログイン' })).not.toBeInTheDocument()
  })

  it('共通の入口では、メールアドレスから学校を探し、無ければ他の方法を案内する', async () => {
    const fetchMock = jest.fn().mockResolvedValue(jsonResponse(404, { error: 'not found' }))
    global.fetch = fetchMock as unknown as typeof fetch
    render(<LoginPage onAuthSuccess={jest.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: '学校のアカウントでログイン' }))
    fireEvent.change(screen.getByLabelText(/学校のメールアドレス/), { target: { value: 'taro@other.example.com' } })
    fireEvent.click(screen.getByRole('button', { name: '次へ' }))
    expect(await screen.findByText(/学校のアカウントでのログインに対応していません/)).toBeInTheDocument()
    expect(fetchMock.mock.calls[0][0]).toBe('/api/auth/school-login/lookup?email=taro%40other.example.com')
  })
  it('Object の組み込みの名前を理由のコードにしても出さない', () => {
    expect(samlErrorMessage('__proto__')).toBeNull()
    expect(samlErrorMessage('constructor')).toBeNull()
    expect(samlErrorMessage('toString')).toBeNull()
  })

  it('問い合わせ番号は、バックエンドが付ける形のときだけ出す', () => {
    global.fetch = jest.fn() as unknown as typeof fetch
    render(<LoginPage onAuthSuccess={jest.fn()} loginErrorCode="auth_failed" loginErrorRef="学校の窓口に電話してください" />)
    expect(screen.getByText(/ログインできませんでした/)).toBeInTheDocument()
    expect(screen.queryByText(/問い合わせ番号/)).not.toBeInTheDocument()
  })

  it('学校の URL が変わったら、前の学校のボタンを残さない（次の学校の取得が失敗しても）', async () => {
    const fetchMock = jest
      .fn()
      .mockResolvedValueOnce(jsonResponse(200, { school_id: 7, idp_display_name: '' }))
      .mockRejectedValueOnce(new TypeError('Failed to fetch'))
    global.fetch = fetchMock as unknown as typeof fetch
    const onAuthSuccess = jest.fn()
    const { rerender } = render(<LoginPage onAuthSuccess={onAuthSuccess} schoolId={7} />)
    expect(await screen.findByText(/学校のログイン画面に移ります/)).toBeInTheDocument()
    rerender(<LoginPage onAuthSuccess={onAuthSuccess} schoolId={8} />)
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
    expect(screen.queryByText(/学校のログイン画面に移ります/)).not.toBeInTheDocument()
  })

  it('学校の設定を取れなかったとき（通信の失敗・5xx）は、黙って消さずに再試行できる', async () => {
    const fetchMock = jest
      .fn()
      .mockResolvedValueOnce(jsonResponse(503, { error: 'unavailable' }))
      .mockResolvedValueOnce(jsonResponse(200, { school_id: 7, idp_display_name: '' }))
    global.fetch = fetchMock as unknown as typeof fetch
    render(<LoginPage onAuthSuccess={jest.fn()} schoolId={7} />)
    expect(await screen.findByText(/学校のアカウントでのログインを確かめられませんでした/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'もう一度試す' }))
    expect(await screen.findByText(/学校のログイン画面に移ります/)).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })
})

describe('LoginPage の学校のメールアドレス欄の振り分け（SOCAIAGENT-985）', () => {
  beforeEach(() => navigateToMock.mockClear())
  afterEach(() => jest.restoreAllMocks())

  async function submitSchoolEmail(email: string) {
    render(<LoginPage onAuthSuccess={jest.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: '学校のアカウントでログイン' }))
    fireEvent.change(screen.getByLabelText(/学校のメールアドレス/), { target: { value: email } })
    fireEvent.click(screen.getByRole('button', { name: '次へ' }))
  }

  it('Microsoft の学園なら、アドレスを付けて Microsoft のログインへ進む', async () => {
    global.fetch = jest.fn().mockResolvedValue(jsonResponse(200, { method: 'microsoft', available: true })) as unknown as typeof fetch
    const go = navigateToMock
    await submitSchoolEmail(' S1@a.example.ac.jp ')
    await waitFor(() => expect(go).toHaveBeenCalledWith('/api/auth/oauth/start?provider=microsoft&email=S1%40a.example.ac.jp'))
  })

  it('SAML の学校なら、従来どおり学校の SAML のログインへ進む', async () => {
    global.fetch = jest.fn().mockResolvedValue(jsonResponse(200, { method: 'saml', school_id: 7, idp_display_name: '' })) as unknown as typeof fetch
    const go = navigateToMock
    await submitSchoolEmail('s1@st.example.ac.jp')
    await waitFor(() => expect(go).toHaveBeenCalledWith('/api/auth/oauth/start?provider=saml&school=7'))
  })

  it('Microsoft の設定が無い環境では進まず、いまは使えないと出す', async () => {
    global.fetch = jest.fn().mockResolvedValue(jsonResponse(200, { method: 'microsoft', available: false })) as unknown as typeof fetch
    const go = navigateToMock
    await submitSchoolEmail('s1@a.example.ac.jp')
    expect(await screen.findByText(/いまは使えません/)).toBeInTheDocument()
    expect(go).not.toHaveBeenCalled()
  })

  it.each([
    ['microsoft_unavailable', /いまは使えません/],
    ['microsoft_tenant_not_allowed', /この学校の利用に登録されていません/],
    ['microsoft_domain_not_allowed', /学校のメールアドレスのアカウントでサインインしてください/],
    ['microsoft_account_exists', /既に登録されています/],
    ['microsoft_tenant_mismatch', /別の学園のアカウントです/],
  ])('Microsoft の拒否の理由（%s）を日本語で出す', (code, text) => {
    global.fetch = jest.fn() as unknown as typeof fetch
    render(<LoginPage onAuthSuccess={jest.fn()} loginErrorCode={code} />)
    expect(screen.getByRole('alert')).toHaveTextContent(text)
  })

  it('学校の管理者の同意の完了は、失敗ではなく完了として出す', () => {
    global.fetch = jest.fn() as unknown as typeof fetch
    render(<LoginPage onAuthSuccess={jest.fn()} loginErrorCode="microsoft_admin_consent_done" />)
    expect(screen.getByText(/組織全体の同意が済みました/)).toBeInTheDocument()
  })
})

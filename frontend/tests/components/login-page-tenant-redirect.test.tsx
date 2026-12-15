/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen } from '@testing-library/react'
import { LoginPage } from '@/components/auth/LoginPage'

// SOCAIAGENT-988: ルートからのログインで学園に結び付いたら、学園のページへ移って改めてログインしてもらう。
// 別の学校のページでは拒否し、所属の学校のページを案内する。メールアドレスは URL に載せない。

jest.mock('@/components/layout/StudentThemeToggle', () => ({ StudentThemeToggle: () => null }))
const mockGoTo = jest.fn()
jest.mock('@/lib/tenant', () => ({
  ...jest.requireActual('@/lib/tenant'),
  goToTenantUrl: (url: string) => mockGoTo(url),
}))

function jsonResponse(status: number, body: unknown) {
  return { ok: status >= 200 && status < 300, status, json: async () => body }
}

function submitLogin(reply: ReturnType<typeof jsonResponse>) {
  global.fetch = jest.fn().mockResolvedValueOnce(reply) as unknown as typeof fetch
  const onAuthSuccess = jest.fn()
  render(<LoginPage onAuthSuccess={onAuthSuccess} />)
  fireEvent.change(screen.getByLabelText(/メールアドレス/), { target: { value: 's@a.example.ac.jp' } })
  fireEvent.change(screen.getByLabelText(/パスワード/), { target: { value: 'password123' } })
  fireEvent.click(screen.getByRole('button', { name: 'ログイン' }))
  return onAuthSuccess
}

describe('LoginPage の学園の判別', () => {
  beforeEach(() => mockGoTo.mockReset())
  afterEach(() => jest.restoreAllMocks())

  it('409 tenant_redirect なら学園のログイン画面へ移り、ログインした扱いにしない', async () => {
    const url = 'http://a.localhost/login?reason=tenant_redirect'
    const onAuthSuccess = submitLogin(jsonResponse(409, { error: 'tenant_redirect', redirect_url: url }))
    expect(await screen.findByText(/所属の学校のページへ移ります/)).toBeInTheDocument()
    expect(mockGoTo).toHaveBeenCalledWith(url)
    expect(mockGoTo.mock.calls[0][0]).not.toContain('s@a.example.ac.jp')
    expect(onAuthSuccess).not.toHaveBeenCalled()
  })

  it('409 tenant_redirect の移動先が学園の /auth/callback なら、ログインした状態で移る文を出す', async () => {
    const url = 'http://a.localhost/auth/callback?provider=password&code=c'
    const onAuthSuccess = submitLogin(jsonResponse(409, { error: 'tenant_redirect', redirect_url: url }))
    expect(await screen.findByText('学校のページへ移動しています。')).toBeInTheDocument()
    expect(mockGoTo).toHaveBeenCalledWith(url)
    expect(onAuthSuccess).not.toHaveBeenCalled()
  })

  it('別のサイトの URL には移らない', async () => {
    submitLogin(jsonResponse(409, { error: 'tenant_redirect', redirect_url: 'https://evil.example.com/login' }))
    expect(await screen.findByText(/ログインに失敗しました/)).toBeInTheDocument()
    expect(mockGoTo).not.toHaveBeenCalled()
  })

  it('403 tenant mismatch なら拒否し、所属の学校のページへのリンクを出す', async () => {
    submitLogin(jsonResponse(403, { error: 'tenant mismatch', redirect_url: 'http://a.localhost/login' }))
    expect(await screen.findByText(/別の学校のページで使います/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '所属の学校のページを開く' })).toHaveAttribute('href', 'http://a.localhost/login')
    expect(mockGoTo).not.toHaveBeenCalled()
  })

  it.each([
    ['email_unverified', 'tenant email not verified', /メールアドレスの確認を済ませてから/],
    ['not_member', 'tenant mismatch', /この学校のページでは使えません/],
  ])('403 の拒否は理由（%s）に合った文を出し、別の学校の文にしない', async (reason, error, want) => {
    submitLogin(jsonResponse(403, { error, reason }))
    expect(await screen.findByText(want)).toBeInTheDocument()
    expect(screen.queryByText(/別の学校のページで使います/)).not.toBeInTheDocument()
  })

  it.each([
    ['outside_domain', /この学校のメールアドレスで登録してください/],
    ['not_member', /この学校のページでは使えません/],
  ])('?reason=%s なら、その理由の案内を出す', (reason, want) => {
    render(<LoginPage onAuthSuccess={jest.fn()} reason={reason} />)
    expect(screen.getByText(want)).toBeInTheDocument()
  })

  it('?reason=tenant_redirect なら、もう一度ログインする案内を出す', () => {
    render(<LoginPage onAuthSuccess={jest.fn()} reason="tenant_redirect" />)
    expect(screen.getByText(/所属の学校のページでもう一度ログインしてください/)).toBeInTheDocument()
  })

  it('?reason=email_unverified なら、未確認で学校に登録できないことと次にすることを出す', () => {
    render(<LoginPage onAuthSuccess={jest.fn()} reason="email_unverified" />)
    expect(screen.getByText(/確認が済んでいないため/)).toBeInTheDocument()
    expect(screen.getByText(/「新規登録」からメールアドレスで登録してください/)).toBeInTheDocument()
  })

  it('?reason=tenant_mismatch なら、このページでは使えないことを出す', () => {
    render(<LoginPage onAuthSuccess={jest.fn()} reason="tenant_mismatch" />)
    expect(screen.getByText(/このページではご利用いただけません/)).toBeInTheDocument()
  })
})

/**
 * @jest-environment jsdom
 */
import { render, screen } from '@testing-library/react'
import { LoginPage } from '@/components/auth/LoginPage'

jest.mock('@/components/layout/StudentThemeToggle', () => ({ StudentThemeToggle: () => null }))

// 学校ごとの SAML ログインは提供しない（SOCAIAGENT-990）。
// Google・GitHub の失敗（/login?error=auth_failed）のメッセージはログイン画面に残す（FR-4）。
describe('LoginPage のログイン方法と失敗の表示', () => {
  beforeEach(() => {
    global.fetch = jest.fn() as unknown as typeof fetch
  })
  afterEach(() => jest.restoreAllMocks())

  it('学校のアカウントでのログイン欄を出さず、Google・GitHub を出す', () => {
    render(<LoginPage onAuthSuccess={jest.fn()} />)
    expect(screen.queryByRole('button', { name: '学校のアカウントでログイン' })).not.toBeInTheDocument()
    expect(screen.queryByLabelText(/学校のメールアドレス/)).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Googleでログイン' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'GitHubでログイン' })).toBeInTheDocument()
    expect(global.fetch).not.toHaveBeenCalled()
  })

  it('Google・GitHub の失敗（auth_failed）で戻ったら、失敗のメッセージを出す', () => {
    render(<LoginPage onAuthSuccess={jest.fn()} loginErrorCode="auth_failed" />)
    expect(screen.getByText('ログインできませんでした。もう一度お試しください。')).toBeInTheDocument()
  })

  it.each(['saml_no_account', 'saml_unavailable', '<script>', '__proto__'])('知らない理由のコード（%s）は出さない', (code) => {
    render(<LoginPage onAuthSuccess={jest.fn()} loginErrorCode={code} />)
    expect(screen.queryByText(/ログインできませんでした/)).not.toBeInTheDocument()
    expect(screen.queryByText(/学校のアカウント/)).not.toBeInTheDocument()
  })
})

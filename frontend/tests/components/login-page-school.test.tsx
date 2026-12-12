/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { LoginPage } from '@/components/auth/LoginPage'

jest.mock('@/components/layout/StudentThemeToggle', () => ({ StudentThemeToggle: () => null }))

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
    expect(fetchMock.mock.calls[0][0]).toBe('/api/auth/saml/lookup?email=taro%40other.example.com')
  })
})

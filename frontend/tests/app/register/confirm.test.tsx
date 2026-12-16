/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import RegisterConfirmPage from '@/app/register/confirm/page-content'
import { authService } from '@/lib/auth'

jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: jest.fn() }),
  useSearchParams: () => new URLSearchParams('token=dummy-token'),
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    verifyRegistration: jest.fn().mockResolvedValue({ email: 'student@example.com' }),
    register: jest.fn(),
    saveAuth: jest.fn(),
  },
}))

describe('RegisterConfirmPage', () => {
  const versions = { terms_version: '2026-12-16', privacy_version: '2026-11-19' }
  const originalFetch = global.fetch

  beforeEach(() => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ ...versions, registration_required: true }),
    })
  })

  afterEach(() => {
    global.fetch = originalFetch
    jest.clearAllMocks()
  })
  // 新規アカウントのパスワード設定画面。autoComplete が無いとブラウザ／パスワード
  // マネージャーが「新しいパスワード」欄と認識せず、生成・確認欄への反映・保存が
  // 働かない（#1479）。/reset-password と同じ new-password を両欄に付ける。
  it('パスワード欄と確認欄の両方に autocomplete="new-password" が付く', async () => {
    render(<RegisterConfirmPage />)

    // トークン検証が解決するまでフォームは出ない。
    const password = await screen.findByLabelText('パスワード *')
    const confirmPassword = screen.getByLabelText('パスワード（確認） *')

    expect(password).toHaveAttribute('autocomplete', 'new-password')
    expect(confirmPassword).toHaveAttribute('autocomplete', 'new-password')
  })

  it('ページ見出しは h1', async () => {
    render(<RegisterConfirmPage />)

    expect(await screen.findByRole('heading', { level: 1 })).toHaveTextContent('会員登録の完了')
  })

  it('現行版への同意をチェックしてから登録する', async () => {
    render(<RegisterConfirmPage />)
    fireEvent.change(await screen.findByLabelText('お名前 *'), { target: { value: 'テスト学生' } })
    fireEvent.change(screen.getByLabelText('パスワード *'), { target: { value: 'example-pass' } })
    fireEvent.change(screen.getByLabelText('パスワード（確認） *'), { target: { value: 'example-pass' } })
    const checkbox = await screen.findByRole('checkbox')
    const submit = screen.getByRole('button', { name: '登録を完了する' })
    expect(submit).toBeDisabled()
    expect(checkbox).not.toBeChecked()
    fireEvent.click(checkbox)
    expect(submit).toBeEnabled()
    fireEvent.click(submit)
    await waitFor(() => expect(authService.register).toHaveBeenCalledWith(
      'student@example.com', 'example-pass', 'テスト学生', '新卒', '', '', 'dummy-token', versions,
    ))
  })
})

/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, within } from '@testing-library/react'
import PageContent from '@/app/reset-password/page-content'
import { authService } from '@/lib/auth'

let mockSearchParams: URLSearchParams

jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: jest.fn() }),
  useSearchParams: () => mockSearchParams,
}))

jest.mock('@/lib/auth', () => ({
  authService: { resetPassword: jest.fn() },
}))

describe('パスワードの再設定', () => {
  it('トークンがない場合は無効なリンクの理由を表示し続ける', () => {
    mockSearchParams = new URLSearchParams()
    render(<PageContent />)

    const alert = screen.getByRole('alert')
    expect(alert).toHaveTextContent('無効なリセットリンクです。')
    expect(within(alert).queryByRole('button', { name: '閉じる' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'パスワードをリセットする' })).toBeDisabled()
    expect(screen.getByRole('link', { name: 'ログインページへ戻る' })).toHaveAttribute('href', '/login')
  })

  it('トークンがある場合は再設定の失敗表示を閉じても入力が残る', async () => {
    mockSearchParams = new URLSearchParams('token=test-token')
    jest.mocked(authService.resetPassword).mockRejectedValueOnce(new Error('再設定できませんでした。'))
    render(<PageContent />)

    const password = screen.getByLabelText(/新しいパスワード/)
    const confirmation = screen.getByLabelText(/パスワード（確認）/)
    fireEvent.change(password, { target: { value: 'test-password' } })
    fireEvent.change(confirmation, { target: { value: 'test-password' } })
    fireEvent.click(screen.getByRole('button', { name: 'パスワードをリセットする' }))

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('再設定できませんでした。')
    fireEvent.click(within(alert).getByRole('button', { name: '閉じる' }))
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(password).toHaveValue('test-password')
    expect(confirmation).toHaveValue('test-password')
  })
})

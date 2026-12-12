/** @jest-environment jsdom */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { CompanyPortalLoginContent } from '@/components/company-portal/CompanyPortalLoginContent'

// 企業ポータルのログイン画面で、失敗の理由が画面に出ること (SOCAIAGENT-913)

const mockPush = jest.fn()
jest.mock('next/navigation', () => ({ useRouter: () => ({ push: mockPush, replace: jest.fn() }) }))
jest.mock('@/components/layout/StudentThemeToggle', () => ({ StudentThemeToggle: () => null }))

function respond(status: number, body: unknown) {
  global.fetch = jest.fn().mockResolvedValue({
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  }) as unknown as typeof fetch
}

function submit() {
  fireEvent.change(screen.getByLabelText(/メールアドレス/), { target: { value: 'hr@example.com' } })
  fireEvent.change(screen.getByLabelText(/パスワード/), { target: { value: 'password123' } })
  fireEvent.click(screen.getByRole('button', { name: 'ログイン' }))
}

describe('CompanyPortalLoginContent', () => {
  beforeEach(() => {
    mockPush.mockReset()
    sessionStorage.clear()
  })

  it('429 のとき試行回数制限の文言を表示し、再送信できる', async () => {
    respond(429, { error: 'Too Many Requests', code: 'TOO_MANY_REQUESTS' })
    render(<CompanyPortalLoginContent />)
    submit()
    expect(await screen.findByText('試行回数の上限に達しました。しばらく時間をおいて再度お試しください。')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'ログイン' })).toBeEnabled()
  })

  it('成功したら遷移まで送信ボタンを無効のままにする（二重送信させない）', async () => {
    respond(200, { company_user_id: 1, company_id: 2, email: 'hr@example.com', name: '担当', role: 'owner' })
    render(<CompanyPortalLoginContent />)
    submit()
    await waitFor(() => expect(mockPush).toHaveBeenCalledWith('/company-portal'))
    expect(screen.getByRole('button', { name: 'ログイン' })).toBeDisabled()
  })
})

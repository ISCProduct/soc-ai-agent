/** @jest-environment jsdom */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import CompanyPortalSetupPage from '@/app/company-portal/setup/page'

const NEXT_ACTION = '招待メールのリンクをもう一度開いてください。開けない場合や期限が切れている場合は、招待した方に招待の再送を依頼してください。'

const mockPush = jest.fn()
let mockSearch = ''
jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: mockPush }),
  useSearchParams: () => new URLSearchParams(mockSearch),
}))

// 規約は同意不要、受諾は指定の失敗を返す
function mockFetch(acceptStatus: number, acceptBody: unknown) {
  global.fetch = jest.fn((input: RequestInfo | URL) => {
    if (String(input) === '/api/terms/current') {
      return Promise.resolve({ ok: true, status: 200, json: async () => ({ required: false }) } as Response)
    }
    return Promise.resolve({ ok: false, status: acceptStatus, json: async () => acceptBody } as Response)
  }) as typeof fetch
}

async function submit() {
  fireEvent.change(screen.getByLabelText(/パスワード/), { target: { value: 'password123' } })
  const button = screen.getByRole('button', { name: '有効化してログイン' })
  await waitFor(() => expect(button).toBeEnabled())
  fireEvent.click(button)
}

describe('企業アカウントの有効化画面（SOCAIAGENT-1058）', () => {
  const originalFetch = global.fetch
  afterEach(() => {
    global.fetch = originalFetch
    mockSearch = ''
  })

  it('URL に招待の値が無いと、無効の理由と次の行動が出て送信できない', async () => {
    mockFetch(400, {})
    const { container } = render(<CompanyPortalSetupPage />)
    expect(await screen.findByText('招待リンクが無効です。')).toBeInTheDocument()
    expect(screen.getByText(NEXT_ACTION)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '有効化してログイン' })).toBeDisabled()
    expect(container.textContent).not.toContain('トークン')
  })

  it.each(['招待リンクの有効期限が切れています', '招待リンクが無効です'])('受諾が「%s」で失敗すると理由と次の行動が出る', async (reason) => {
    mockSearch = 'token=abc'
    mockFetch(400, { code: 'VALIDATION_ERROR', error: reason })
    const { container } = render(<CompanyPortalSetupPage />)
    await submit()
    expect(await screen.findByText(reason)).toBeInTheDocument()
    expect(screen.getByText(NEXT_ACTION)).toBeInTheDocument()
    expect(container.textContent).not.toContain('トークン')
    expect(container.textContent).not.toContain('abc')
  })

  it('リンク以外の理由では次の行動を足さない', async () => {
    mockSearch = 'token=abc'
    mockFetch(400, { code: 'VALIDATION_ERROR', error: 'パスワードは8文字以上で入力してください' })
    render(<CompanyPortalSetupPage />)
    await submit()
    expect(await screen.findByText('パスワードは8文字以上で入力してください')).toBeInTheDocument()
    expect(screen.queryByText(NEXT_ACTION)).not.toBeInTheDocument()
  })
})

/**
 * @jest-environment jsdom
 */
import { render, screen } from '@testing-library/react'
import PageContent from '@/app/verify-email/page-content'

// メールアドレスの確認の画面。失敗の本文をそのまま出さないことと、速度制限(429)をリンクの問題と言わないこと(SOCAIAGENT-991)。

const mockSearchParams = { value: new URLSearchParams('token=abc') }

jest.mock('next/navigation', () => ({
  useSearchParams: () => mockSearchParams.value,
  useRouter: () => ({ push: jest.fn() }),
}))

function respond(status: number, body: unknown) {
  global.fetch = jest.fn().mockResolvedValue({
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  }) as unknown as typeof fetch
}

describe('メールアドレスの確認の画面', () => {
  beforeEach(() => {
    mockSearchParams.value = new URLSearchParams('token=abc')
  })
  afterEach(() => {
    jest.restoreAllMocks()
  })

  it('確認できたら完了の文言を出す', async () => {
    respond(200, { message: 'メールアドレスを確認しました。ログインしてください。' })
    render(<PageContent />)
    expect(await screen.findByText('メールアドレスを確認しました。ログインしてください。')).toBeInTheDocument()
  })

  it('429 なら上限の文言を出す(リンクが無効とは言わない)', async () => {
    respond(429, { message: 'Too Many Requests' })
    render(<PageContent />)
    expect(await screen.findByText('試行回数の上限に達しました。しばらく時間をおいて再度お試しください。')).toBeInTheDocument()
    expect(screen.queryByText(/期限切れか無効/)).not.toBeInTheDocument()
  })

  it('トークンが無効なら、本文のオブジェクトではなく案内の文言を出す', async () => {
    respond(400, { error: 'invalid token', code: 'VALIDATION_ERROR' })
    render(<PageContent />)
    expect(await screen.findByText('認証に失敗しました。リンクが期限切れか無効です。')).toBeInTheDocument()
  })
})

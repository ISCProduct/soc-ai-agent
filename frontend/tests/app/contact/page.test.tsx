/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, within } from '@testing-library/react'
import ContactPageContent from '@/app/contact/page-content'
import { CONTACT_BFF_400_BODY } from '@/tests/fixtures/contact'

// お問い合わせフォーム（SOCAIAGENT-895）。プライバシーポリシー第7項が案内する窓口。
jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: jest.fn(), back: jest.fn() }),
}))

function fillForm() {
  fireEvent.mouseDown(screen.getByRole('combobox', { name: /お問い合わせの種別/ }))
  fireEvent.click(within(screen.getByRole('listbox')).getByRole('option', { name: '削除依頼' }))
  fireEvent.change(screen.getByLabelText(/お名前/), { target: { value: '合成 太郎' } })
  fireEvent.change(screen.getByLabelText(/返信先メールアドレス/), { target: { value: 'taro@example.com' } })
  fireEvent.change(screen.getByLabelText(/お問い合わせ内容/), { target: { value: 'データを削除してください' } })
}

describe('お問い合わせフォーム', () => {
  beforeEach(() => {
    global.fetch = jest.fn()
  })

  afterEach(() => {
    jest.restoreAllMocks()
  })

  it('入力を /api/contact へ送り、受付番号つきの完了表示に切り替える', async () => {
    ;(global.fetch as jest.Mock).mockResolvedValue({
      ok: true,
      status: 201,
      json: async () => ({ id: 12, message: 'お問い合わせを受け付けました。' }),
    })
    render(<ContactPageContent />)
    fillForm()
    fireEvent.click(screen.getByRole('button', { name: '送信する' }))

    expect(await screen.findByText(/受付番号: 12/)).toBeInTheDocument()
    // 送信の結果として後から差し込む通知なので、読み上げられるよう role="alert" で出す（#2217）
    expect(screen.getByRole('alert')).toHaveTextContent('お問い合わせを受け付けました。')
    expect((global.fetch as jest.Mock).mock.calls).toHaveLength(1)
    const [url, init] = (global.fetch as jest.Mock).mock.calls[0] as [string, { method: string; body: string }]
    expect(url).toBe('/api/contact')
    expect(init.method).toBe('POST')
    expect(JSON.parse(init.body)).toEqual({
      category: 'deletion',
      name: '合成 太郎',
      email: 'taro@example.com',
      body: 'データを削除してください',
    })
    expect(screen.queryByRole('button', { name: '送信する' })).not.toBeInTheDocument()
  })

  it('必須が空・形式が不正なら送らずに、各入力欄の近くに案内を出す', () => {
    render(<ContactPageContent />)
    fireEvent.change(screen.getByLabelText(/返信先メールアドレス/), { target: { value: 'not-an-email' } })
    fireEvent.click(screen.getByRole('button', { name: '送信する' }))

    expect(screen.getByText('お問い合わせの種別を選んでください')).toBeInTheDocument()
    expect(screen.getByText('お名前を入力してください')).toBeInTheDocument()
    expect(screen.getByText('メールアドレスの形式を確認してください')).toBeInTheDocument()
    expect(screen.getByText('お問い合わせ内容を入力してください')).toBeInTheDocument()
    expect(global.fetch).not.toHaveBeenCalled()
  })

  it('送信に失敗したら入力を残したままエラーを出す', async () => {
    ;(global.fetch as jest.Mock).mockResolvedValue({
      ok: false,
      status: 429,
      json: async () => ({ error: '処理に失敗しました。', status: 429 }),
    })
    render(<ContactPageContent />)
    fillForm()
    fireEvent.click(screen.getByRole('button', { name: '送信する' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('送信回数の上限')
    expect(screen.getByLabelText(/お問い合わせ内容/)).toHaveValue('データを削除してください')
    expect(screen.getByRole('button', { name: '送信する' })).toBeEnabled()
  })

  it('サーバーの入力エラー（400）は、BFF が返す本文から理由だけを出す（生の JSON を出さない）', async () => {
    ;(global.fetch as jest.Mock).mockResolvedValue({
      ok: false,
      status: 400,
      // Backend の実際の 400 を /api/contact（BFF）に通した出力（tests/api/contact-route.test.ts で確認）
      json: async () => CONTACT_BFF_400_BODY,
    })
    render(<ContactPageContent />)
    fillForm()
    fireEvent.click(screen.getByRole('button', { name: '送信する' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(/^メールアドレスの形式が正しくありません$/)
  })

  it('文字数は絵文字も1文字として数える（Backend のコードポイント数と揃える）', () => {
    render(<ContactPageContent />)
    fireEvent.change(screen.getByLabelText(/お名前/), { target: { value: '😀'.repeat(100) } })
    fireEvent.change(screen.getByLabelText(/お問い合わせ内容/), { target: { value: '😀😀' } })

    expect(screen.getByText('2 / 5000文字')).toBeInTheDocument()
    // 100文字ちょうどの名前は通す（UTF-16 では 200 になる）
    fireEvent.click(screen.getByRole('button', { name: '送信する' }))
    expect(screen.queryByText('お名前は100文字以内で入力してください')).not.toBeInTheDocument()
    // 入力欄の maxLength（UTF-16 で数える）で途中を切らない
    expect(screen.getByLabelText(/お名前/)).not.toHaveAttribute('maxlength')
  })

  it('絵文字で上限を超えたら案内を出して送らない', () => {
    render(<ContactPageContent />)
    fireEvent.change(screen.getByLabelText(/お名前/), { target: { value: '😀'.repeat(101) } })
    fireEvent.click(screen.getByRole('button', { name: '送信する' }))

    expect(screen.getByText('お名前は100文字以内で入力してください')).toBeInTheDocument()
    expect(global.fetch).not.toHaveBeenCalled()
  })
})

/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen } from '@testing-library/react'
import { findMainContent, SkipToContentLink } from '@/components/layout/SkipToContentLink'

let mockPathname = '/results'
jest.mock('next/navigation', () => ({
  usePathname: () => mockPathname,
}))

// #2215: 学生画面にも「本文へスキップ」を付ける
describe('SkipToContentLink', () => {
  beforeEach(() => {
    mockPathname = '/results'
  })

  it('学生画面では、本文へのスキップのリンクを最初に出す', () => {
    render(
      <>
        <SkipToContentLink />
        <button type="button">ヘッダーのボタン</button>
      </>,
    )
    const links = screen.getAllByRole('link')
    expect(links[0]).toHaveTextContent('本文へスキップ')
    expect(links[0]).toHaveAttribute('href', '#main-content')
  })

  it.each(['/admin', '/admin/users', '/company-portal', '/login'])('自分のシェルを持つ画面・ログイン前の画面（%s）には出さない', (path) => {
    mockPathname = path
    render(<SkipToContentLink />)
    expect(screen.queryByRole('link', { name: '本文へスキップ' })).not.toBeInTheDocument()
  })

  it('押すと、本文の最初の見出しへフォーカスを移す（見出しは Tab の順には入れない）', () => {
    render(
      <>
        <SkipToContentLink />
        <header>
          <button type="button">戻る</button>
        </header>
        <h1>応募の管理</h1>
      </>,
    )
    fireEvent.click(screen.getByRole('link', { name: '本文へスキップ' }))
    const heading = screen.getByRole('heading', { name: '応募の管理' })
    expect(heading).toHaveFocus()
    expect(heading).toHaveAttribute('tabindex', '-1')
  })

  it('本文の入口は #main-content・<main>・h1・h2 の順に探す', () => {
    document.body.innerHTML = '<h2>小見出し</h2><h1>見出し</h1>'
    expect(findMainContent()?.textContent).toBe('見出し')
    document.body.innerHTML = '<h1>見出し</h1><main>本文</main>'
    expect(findMainContent()?.textContent).toBe('本文')
    document.body.innerHTML = '<main>本文</main><div id="main-content">入口</div>'
    expect(findMainContent()?.textContent).toBe('入口')
    document.body.innerHTML = '<h2>小見出し</h2>'
    expect(findMainContent()?.textContent).toBe('小見出し')
    document.body.innerHTML = '<p>文だけ</p>'
    expect(findMainContent()).toBeNull()
  })

  it('本文の入口が見つからなければ、リンクの既定の動き（#main-content への移動）のままにする', () => {
    render(<SkipToContentLink />)
    const link = screen.getByRole('link', { name: '本文へスキップ' })
    const event = new MouseEvent('click', { bubbles: true, cancelable: true })
    link.dispatchEvent(event)
    expect(event.defaultPrevented).toBe(false)
  })
})

/**
 * @jest-environment jsdom
 */
import { render, screen, within } from '@testing-library/react'
import { LandingContent } from '@/components/landing/LandingContent'

// SOCAIAGENT-543 / #2094: 公開のランディングページを節ごとの部品に分けても、節の並び・見出し・入口が変わらないこと
describe('公開のランディングページの構成', () => {
  it('節は FV → 課題 → 使ってみる → 学校 → できること → 入口 → FAQ → クロージングの順に並ぶ', () => {
    const { container } = render(<LandingContent />)
    const main = container.querySelector('main#top') as HTMLElement
    expect(within(main).getByRole('heading', { level: 1 })).toHaveTextContent('何から始めればいいか分からない就活を、最初の一歩から。')
    expect(Array.from(main.querySelectorAll('section')).map((s) => s.id)).toEqual(['issue', 'walkthrough', 'school', 'solution', 'entrances', 'faq'])
    expect(within(main).getAllByRole('heading', { level: 2 }).map((h) => h.textContent)).toEqual([
      '就活でつまずくのは、だいたい同じところです。',
      '面接の前日に、答えが出てこないとき。',
      '授業も、制作課題も、就職の材料になります。',
      '自己PRが書けないときも、面接で答えがまとまらないときも。',
      'ご利用の方を選んでください。',
      'よくあるご質問',
    ])
    // クロージング
    expect(main).toHaveTextContent('登録して、最初の質問に答えるところから。')
  })

  it('3者の入口は、それぞれの画面へのリンクになる', () => {
    render(<LandingContent />)
    const entrances = document.getElementById('entrances') as HTMLElement
    expect(within(entrances).getByRole('link', { name: '無料で診断を始める' })).toHaveAttribute('href', '/login')
    expect(within(entrances).getByRole('link', { name: '企業ポータルへ' })).toHaveAttribute('href', '/company-portal/sign-in')
    expect(within(entrances).getByRole('link', { name: '管理画面へ' })).toHaveAttribute('href', '/admin')
  })

  it('FV とクロージングの主操作は /login へ、FV の補助のリンクは入口の節へ進む', () => {
    render(<LandingContent />)
    const starts = screen.getAllByRole('link', { name: '無料で診断を始める' })
    // FV・入口・クロージングの3か所
    expect(starts).toHaveLength(3)
    for (const link of starts) expect(link).toHaveAttribute('href', '/login')
    expect(screen.getByRole('link', { name: '企業・学校の方はこちら' })).toHaveAttribute('href', '#entrances')
  })

  it('解決策は4つ、FAQ は4つ', () => {
    render(<LandingContent />)
    expect(within(document.getElementById('solution') as HTMLElement).getAllByRole('heading', { level: 3 })).toHaveLength(4)
    expect(within(document.getElementById('faq') as HTMLElement).getAllByRole('heading', { level: 3 })).toHaveLength(4)
  })
})

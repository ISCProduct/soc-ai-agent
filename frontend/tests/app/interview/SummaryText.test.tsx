/**
 * @jest-environment jsdom
 */
import { render, screen } from '@testing-library/react'
import SummaryText from '@/app/interview/components/summary/SummaryText'
import { getSummaryColors } from '@/app/interview/components/summary/summaryColors'

// SOCAIAGENT-1011: AI 面接レポートの総合評価は AI の評価なので、確定した評価ではないことを同じ枠の中で添える
const colors = getSummaryColors('comfortable', 'light')
const NOTE = 'AIが回答から評価した参考値です。'

describe('SummaryText 総合評価', () => {
  it('総合スコアを出すときは、同じ枠の中に AI による参考値である旨を出す', () => {
    const { container } = render(
      <SummaryText summaryText="落ち着いて話せていました" scores={{ 論理性: 4, 熱意: 3 }} colors={colors} />,
    )
    expect(screen.getByText('3.5 / 5')).toBeInTheDocument()
    const paper = container.firstElementChild as HTMLElement
    expect(paper).toContainElement(screen.getByText(NOTE))
    expect(paper).toContainElement(screen.getByText('総合評価'))
  })

  it('評価項目が無く総合スコアを出さないときは、注記も出さない', () => {
    render(<SummaryText summaryText="要約" scores={{}} colors={colors} />)
    expect(screen.queryByText(/ \/ 5$/)).not.toBeInTheDocument()
    expect(screen.queryByText(NOTE)).not.toBeInTheDocument()
  })

  it('点数が無い（null）ときも注記を出さない', () => {
    render(<SummaryText summaryText="要約" scores={null} colors={colors} />)
    expect(screen.queryByText(NOTE)).not.toBeInTheDocument()
  })
})

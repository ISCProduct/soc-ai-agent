/**
 * @jest-environment jsdom
 */
import { render, screen } from '@testing-library/react'
import { ThemeProvider } from '@mui/material/styles'
import { MarkLabel } from '@/components/company-portal/MarkLabel'
import { PipelineBand } from '@/components/company-portal/PipelineBand'
import { createCompanyMuiTheme } from '@/lib/company/theme'
import { applicationMark } from '@/lib/company/marks'

// 案C では朱は「止まっている・失敗」だけ。進行中の状態は墨にし、字形と文字で伝える（SOCAIAGENT-982）。
const INK = 'rgb(26, 26, 26)'
const ALERT = 'rgb(184, 50, 42)'

function renderWithTheme(ui: React.ReactElement) {
  return render(<ThemeProvider theme={createCompanyMuiTheme()}>{ui}</ThemeProvider>)
}

describe('状態表示の色', () => {
  it('対応待ち（応募済み）は朱で塗らず墨で、字形と文字を添える', () => {
    renderWithTheme(<MarkLabel {...applicationMark('applied')} />)
    const label = screen.getByText('応募済み')
    expect(label).toHaveStyle({ color: INK })
    expect(label).toHaveTextContent('● 応募済み')
  })

  it('止まっている状態（不採用）だけを朱にする', () => {
    renderWithTheme(<MarkLabel {...applicationMark('rejected')} />)
    expect(screen.getByText('不採用')).toHaveStyle({ color: ALERT })
  })

  it('パイプライン帯でも朱は不採用の段階だけに使う', () => {
    renderWithTheme(<PipelineBand counts={{}} selected="" onSelect={() => {}} />)
    const buttons = screen.getAllByRole('button')
    const red = buttons.filter((b) => b.className.includes('MuiButton-colorError') || b.className.includes('MuiButton-colorWarning'))
    expect(red.map((b) => b.textContent)).toEqual(['×不採用 0'])
  })
})

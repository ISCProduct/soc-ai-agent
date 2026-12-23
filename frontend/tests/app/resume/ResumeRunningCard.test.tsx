/**
 * @jest-environment jsdom
 */
import { act, render, screen } from '@testing-library/react'
import { ResumeRunningCard, formatElapsed } from '@/app/resume/components/ResumeRunningCard'

function renderCard(progress: { stage: number; percent: number } | null, earlyScore: { score: number; itemScoresJson?: string | null; summary: string } | null = null) {
  return render(
    <ResumeRunningCard progress={progress} earlyScore={earlyScore} fileName="履歴書.pdf" targetLabel="サンプル株式会社" candidateLabel="新卒" onCancel={() => {}} />,
  )
}

describe('ResumeRunningCard', () => {
  afterEach(() => jest.useRealTimers())

  it('進み具合の％・段階・状態の文言を出す', () => {
    renderCard({ stage: 2, percent: 70 })
    const bar = screen.getByRole('progressbar', { name: 'レビューの進み具合' })
    expect(bar).toHaveAttribute('aria-valuenow', '70')
    expect(screen.getByRole('status')).toHaveTextContent('レポートを書いています')
    expect(screen.getByText('進み具合の目安（3 / 4 段階目）')).toBeInTheDocument()
    // 色だけで示さず、文言で状態を伝える
    expect(screen.getAllByText('完了')).toHaveLength(2)
    expect(screen.getAllByText('進行中')).toHaveLength(1)
    expect(screen.getAllByText('待機中')).toHaveLength(1)
  })

  it('先出しのスコア・内訳・総評があれば、指摘を待たずに出す（SOCAIAGENT-1026）', () => {
    renderCard({ stage: 2, percent: 70 }, { score: 90, itemScoresJson: '{"specificity":5,"achievement":3}', summary: '具体性が高い書類です' })
    expect(screen.getByText('具体性が高い書類です')).toBeInTheDocument()
    expect(screen.getByText('90')).toBeInTheDocument()
    expect(screen.getByText('5 / 5')).toBeInTheDocument()
    expect(screen.getByText('3 / 5')).toBeInTheDocument()
    expect(screen.getByText('指摘を作成しています')).toBeInTheDocument()
  })

  it('先出しのスコア欄は status として読み上げ対象になる', () => {
    renderCard({ stage: 2, percent: 70 }, { score: 90, summary: '具体性が高い書類です' })
    expect(screen.getAllByRole('status').some((e) => e.textContent?.includes('具体性が高い書類です'))).toBe(true)
  })

  it('先出しが無いときはスコアの欄を出さない', () => {
    renderCard({ stage: 2, percent: 70 })
    expect(screen.queryByText('指摘を作成しています')).not.toBeInTheDocument()
  })

  it('次の進捗が来なくても、時間に応じて少しずつ進む（SOCAIAGENT-844）', () => {
    jest.useFakeTimers()
    renderCard({ stage: 2, percent: 50 })
    const now = () => Number(screen.getByRole('progressbar').getAttribute('aria-valuenow'))
    expect(now()).toBe(50)
    act(() => { jest.advanceTimersByTime(10_000) })
    expect(now()).toBeGreaterThan(50)
    expect(now()).toBeLessThan(85)
  })

  it('新しい段階の進捗が届いたら、その値まで追いつく（SOCAIAGENT-844）', () => {
    jest.useFakeTimers()
    const { rerender } = renderCard({ stage: 0, percent: 5 })
    rerender(
      <ResumeRunningCard progress={{ stage: 1, percent: 30 }} fileName="履歴書.pdf" targetLabel="サンプル株式会社" candidateLabel="新卒" onCancel={() => {}} />,
    )
    act(() => { jest.advanceTimersByTime(5_000) })
    expect(Number(screen.getByRole('progressbar').getAttribute('aria-valuenow'))).toBeGreaterThanOrEqual(30)
  })

  it('進捗を受け取る前は 0% から始める', () => {
    renderCard(null)
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '0')
    expect(screen.getByRole('status')).toHaveTextContent('書類を読み取っています')
  })

  it('範囲外の段階番号は最終段階として表示する', () => {
    renderCard({ stage: 9, percent: 85 })
    expect(screen.getByRole('status')).toHaveTextContent('仕上げをしています')
    expect(screen.getByText('進み具合の目安（4 / 4 段階目）')).toBeInTheDocument()
  })

  it('目安の60秒を超えたら「お知らせ」を出す', () => {
    jest.useFakeTimers()
    renderCard({ stage: 3, percent: 85 })
    expect(screen.queryByText('お知らせ')).not.toBeInTheDocument()
    act(() => {
      jest.advanceTimersByTime(61_000)
    })
    // 読み上げのため、常設のライブリージョンの中に出す
    expect(screen.getByText('お知らせ').closest('[aria-live="polite"]')).not.toBeNull()
    expect(screen.getByText('目安 30〜60秒を超えています')).toBeInTheDocument()
  })
})

describe('formatElapsed', () => {
  it.each([
    [0, '0秒'],
    [41, '41秒'],
    [78, '1分18秒'],
  ])('%i 秒 → %s', (sec, want) => {
    expect(formatElapsed(sec)).toBe(want)
  })
})

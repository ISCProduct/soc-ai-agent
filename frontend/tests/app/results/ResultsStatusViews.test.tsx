/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen } from '@testing-library/react'
import {
  ResultsEmptyView,
  ResultsErrorView,
  ResultsLoadingView,
  ResultsNoMatchView,
} from '@/app/results/components/ResultsStatusViews'

describe('ResultsStatusViews', () => {
  it('loading ビューは一覧の形の Skeleton と計算中であることを示す', () => {
    render(<ResultsLoadingView />)
    expect(screen.getByText('希望条件との適合度を計算しています')).toBeInTheDocument()
    expect(screen.getByRole('status', { name: 'おすすめ企業を読み込み中' })).toBeInTheDocument()
  })

  // #2220: 0件はエラーの見た目にせず、何が無いか・なぜか・次にすること（主な操作は1つ）を出す
  describe('empty ビュー（推薦0件）', () => {
    it('何が無いかを名指しし、エラー（alert）にしない', () => {
      render(<ResultsEmptyView reason="matching_results_empty" onBackToChat={() => {}} />)
      expect(screen.getByText('おすすめ企業がまだありません')).toBeInTheDocument()
      expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    })

    it('根拠が足りないときは、回答の根拠が足りない旨と、診断チャットへの導線を主な操作として出す', () => {
      const onBackToChat = jest.fn()
      render(<ResultsEmptyView reason="insufficient_user_scores" onBackToChat={onBackToChat} />)
      expect(screen.getByText(/回答の根拠が足りません/)).toBeInTheDocument()
      const buttons = screen.getAllByRole('button')
      expect(buttons).toHaveLength(1)
      fireEvent.click(screen.getByRole('button', { name: '診断チャットを続ける' }))
      expect(onBackToChat).toHaveBeenCalledTimes(1)
    })

    it('診断直後の計算待ちでは「もう一度読み込む」を主にし、チャットへの導線は控えめに出す', () => {
      const onReload = jest.fn()
      const onBackToChat = jest.fn()
      render(<ResultsEmptyView reason="matching_results_empty" onBackToChat={onBackToChat} onReload={onReload} />)
      const primary = screen.getByRole('button', { name: 'もう一度読み込む' })
      expect(primary).toHaveClass('MuiButton-contained')
      expect(screen.getByRole('button', { name: '診断チャットに戻る' })).not.toHaveClass('MuiButton-contained')
      fireEvent.click(primary)
      expect(onReload).toHaveBeenCalledTimes(1)
    })

    it('企業側のデータが無いときは、公開を待つ旨を出す', () => {
      render(<ResultsEmptyView reason="insufficient_company_data" onBackToChat={() => {}} />)
      expect(screen.getByText(/公開済みの企業データがありません/)).toBeInTheDocument()
    })
  })

  // #2220: 本当のエラーだけを出す。role="alert"・字形・主な操作は「もう一度読み込む」で、3つ並べない
  describe('error ビュー（取得の失敗）', () => {
    it('role="alert" にエラー文と字形があり、主な操作は「もう一度読み込む」', () => {
      const onReload = jest.fn()
      render(<ResultsErrorView error="企業データの取得に失敗しました" onBack={() => {}} onReload={onReload} />)
      const alert = screen.getByRole('alert')
      expect(alert).toHaveTextContent('企業データの取得に失敗しました')
      expect(alert.querySelector('svg')).not.toBeNull()
      const primary = screen.getByRole('button', { name: 'もう一度読み込む' })
      expect(primary).toHaveClass('MuiButton-contained')
      fireEvent.click(primary)
      expect(onReload).toHaveBeenCalledTimes(1)
    })

    it('操作を3つ並べない（「最初からやり直す」を出さない）', () => {
      const onBack = jest.fn()
      render(<ResultsErrorView error="企業データの取得に失敗しました" onBack={onBack} onReload={() => {}} />)
      expect(screen.getAllByRole('button')).toHaveLength(2)
      expect(screen.queryByRole('button', { name: '最初からやり直す' })).not.toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: '診断チャットに戻る' }))
      expect(onBack).toHaveBeenCalledTimes(1)
    })
  })

  // SOCAIAGENT-1018: 推薦が 0 件でも行き止まりにせず、理由と、診断を捨てずに進める操作を出す
  describe('no-match ビュー（企業リストが空）', () => {
    it('何が無いかと、その理由を出す（エラーの見た目にしない）', () => {
      render(<ResultsNoMatchView onReset={() => {}} onBackToChat={() => {}} />)
      expect(screen.getByText('適合する企業が見つかりませんでした')).toBeInTheDocument()
      expect(screen.getByText(/公開中の企業の中に見つかりませんでした/)).toBeInTheDocument()
      expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    })

    it('「企業を探す」は企業一覧（/companies）へのリンク', () => {
      render(<ResultsNoMatchView onReset={() => {}} onBackToChat={() => {}} />)
      expect(screen.getByRole('link', { name: '企業を探す' })).toHaveAttribute('href', '/companies')
    })

    it('「AIとの相談を続ける」は相談へ戻り、診断（セッションの記録）を消さない', () => {
      const onReset = jest.fn()
      const onBackToChat = jest.fn()
      render(<ResultsNoMatchView onReset={onReset} onBackToChat={onBackToChat} />)
      fireEvent.click(screen.getByRole('button', { name: 'AIとの相談を続ける' }))
      expect(onBackToChat).toHaveBeenCalledTimes(1)
      expect(onReset).not.toHaveBeenCalled()
    })

    it('「最初からやり直す」は控えめなテキストのボタンで残し、どうなるかを添える', () => {
      const onReset = jest.fn()
      const onBackToChat = jest.fn()
      render(<ResultsNoMatchView onReset={onReset} onBackToChat={onBackToChat} />)
      const reset = screen.getByRole('button', { name: '最初からやり直す' })
      expect(reset).toHaveClass('MuiButton-text')
      expect(reset).toHaveAccessibleDescription('新しい診断を最初から始めます。今の診断の会話はチャット履歴に残ります。')
      fireEvent.click(reset)
      expect(onReset).toHaveBeenCalledTimes(1)
      expect(onBackToChat).not.toHaveBeenCalled()
    })
  })
})

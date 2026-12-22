/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen } from '@testing-library/react'
import { ChatModals } from '@/components/mui-chat/components/ChatModals'

// #2212: 強制終了モーダルで、キーボードだけで使う人が行き詰まらないこと。
// 意図して閉じない作りは残し、閉じられない理由を文で示し、押せる操作を必ず1つ残す。
const baseProps = {
  showCompletionModal: false,
  showEndChatModal: false,
  showTerminationModal: false,
  allPhasesCompleted: false,
  onContinueChat: jest.fn(),
  onViewResults: jest.fn(),
  onCancelEndChat: jest.fn(),
  onConfirmEndChat: jest.fn(),
}

describe('ChatModals 強制終了モーダル', () => {
  const setup = () => {
    const onStartNewSession = jest.fn()
    render(<ChatModals {...baseProps} showTerminationModal onStartNewSession={onStartNewSession} />)
    return { onStartNewSession, button: screen.getByRole('button', { name: '新しく始める' }) }
  }

  it('「新しく始める」が Tab で届く（tabIndex で外していない）', () => {
    const { button } = setup()
    expect(button).not.toHaveAttribute('tabindex', '-1')
  })

  it('開いたときに「新しく始める」にフォーカスが移る', () => {
    const { button } = setup()
    expect(button).toHaveFocus()
  })

  it('押すと新しいセッションを始める', () => {
    const { button, onStartNewSession } = setup()
    fireEvent.click(button)
    expect(onStartNewSession).toHaveBeenCalledTimes(1)
  })

  it('Esc では閉じないので、閉じられない理由を画面の文で示す', () => {
    setup()
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(screen.getByText(/この画面は閉じられません/)).toBeInTheDocument()
  })

  it('既定の「新しく始める」は、いまのセッションの記録を消す', () => {
    sessionStorage.setItem('chatSessionId', '12')
    localStorage.setItem('currentSessionId', '12')
    render(<ChatModals {...baseProps} showTerminationModal />)
    // jsdom は読み込み直し（location.reload）を実装していないので、エラーの出力だけ抑える
    const spy = jest.spyOn(console, 'error').mockImplementation(() => {})
    fireEvent.click(screen.getByRole('button', { name: '新しく始める' }))
    spy.mockRestore()
    expect(sessionStorage.getItem('chatSessionId')).toBeNull()
    expect(localStorage.getItem('currentSessionId')).toBeNull()
  })
})

describe('ChatModals 分析完了モーダル（全フェーズ完了）', () => {
  it('「結果を見る」がキーボードで届き、押すと結果へ進む', () => {
    const onViewResults = jest.fn()
    render(<ChatModals {...baseProps} showCompletionModal allPhasesCompleted onViewResults={onViewResults} />)
    const button = screen.getByRole('button', { name: '結果を見る' })
    expect(button).not.toHaveAttribute('tabindex', '-1')
    expect(screen.queryByRole('button', { name: 'チャットを続ける' })).not.toBeInTheDocument()
    fireEvent.click(button)
    expect(onViewResults).toHaveBeenCalledTimes(1)
  })
})

describe('ChatModals チャット終了の確認', () => {
  // #2219: 以前は warning.main（白地で 2.9:1）だった。表示設定に追従する flag の色（白地で 4.5:1 以上）を使う
  it('見出し「チャットを終了しますか？」の色は、テーマが配る flag の色（CSS 変数）', () => {
    render(<ChatModals {...baseProps} showEndChatModal />)
    expect(getComputedStyle(screen.getByText('チャットを終了しますか？')).color).toContain('var(--ui-flag')
  })

  // SOCAIAGENT-1013: 終了で消えるのはブラウザ側の記録だけで、サーバーの会話は残る。「削除」と書かず、行き先を示す
  it('「削除」と書かず、会話がチャット履歴に残ることと、その行き先を示す', () => {
    render(<ChatModals {...baseProps} showEndChatModal />)
    const dialog = screen.getByRole('dialog')
    expect(dialog).not.toHaveTextContent('削除')
    expect(dialog).not.toHaveTextContent('セッション')
    expect(dialog).toHaveTextContent('これまでの会話はチャット履歴から見られます。')
    expect(screen.getByRole('link', { name: 'チャット履歴' })).toHaveAttribute('href', '/chat-history')
  })

  it('「終了する」で確定し、「キャンセル」で閉じる', () => {
    const onConfirmEndChat = jest.fn()
    const onCancelEndChat = jest.fn()
    render(<ChatModals {...baseProps} showEndChatModal onConfirmEndChat={onConfirmEndChat} onCancelEndChat={onCancelEndChat} />)
    fireEvent.click(screen.getByRole('button', { name: '終了する' }))
    expect(onConfirmEndChat).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
    expect(onCancelEndChat).toHaveBeenCalledTimes(1)
  })
})

describe('ChatModals 強制終了モーダルの文言', () => {
  it('ボタンも本文と同じく「新しく始める」と呼び、「セッション」の語を使わない', () => {
    render(<ChatModals {...baseProps} showTerminationModal />)
    expect(screen.getByRole('dialog')).not.toHaveTextContent('セッション')
  })
})

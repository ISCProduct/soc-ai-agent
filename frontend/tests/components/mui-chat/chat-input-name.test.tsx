/** @jest-environment jsdom */

import { createRef } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { ChatInputBar } from '@/components/mui-chat/components/ChatInputBar'

/**
 * チャットの入力欄には、読み上げの名前がある（SOCAIAGENT-1021）。
 * placeholder は入力すると消えるので名前にならない。入力中も同じ名前で取れることを確かめる。
 */
function renderBar(input: string) {
  render(
    <ChatInputBar
      analysisComplete={false}
      showChoiceButtons={false}
      choiceOptions={[]}
      selectedChoiceValue={null}
      input={input}
      inputPlaceholder="メッセージを入力..."
      isLoading={false}
      historyLoadError={null}
      canSend
      inputRef={createRef()}
      onInputChange={() => {}}
      onSelectChoice={() => {}}
      onSend={() => {}}
      onOtherChoice={() => {}}
      onShowCompletionModal={() => {}}
    />,
  )
}

describe('チャットの入力欄の名前', () => {
  it('空のときも、入力中も「メッセージを入力」という名前で取れる', () => {
    renderBar('')
    const box = screen.getByRole('textbox', { name: 'メッセージを入力' })
    fireEvent.change(box, { target: { value: 'こんにちは' } })
    expect(screen.getByRole('textbox', { name: 'メッセージを入力' })).toBeInTheDocument()
  })

  it('入力済みの文があっても名前は変わらない', () => {
    renderBar('就職先の相談をしたい')
    expect(screen.getByRole('textbox', { name: 'メッセージを入力' })).toHaveValue('就職先の相談をしたい')
  })
})

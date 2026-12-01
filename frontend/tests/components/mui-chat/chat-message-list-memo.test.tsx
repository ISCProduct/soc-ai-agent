/**
 * @jest-environment jsdom
 */
import { createRef } from 'react'
import { render, screen } from '@testing-library/react'
import { ChatMessageList } from '@/components/mui-chat/components/ChatMessageList'
import type { Message } from '@/components/mui-chat/types'

// SOCAIAGENT-550 / #2086: 入力欄に1文字打つたびに親（MuiChat）が描き直されても、
// 変わっていない発言は描き直さない。発言を1件描くたびに呼ばれる messageAccessibleLabel の回数で数える。
const mockLabelCalls: string[] = []
jest.mock('@/components/mui-chat/utils', () => {
  const actual = jest.requireActual('@/components/mui-chat/utils')
  return {
    ...actual,
    messageAccessibleLabel: (role: string, timestamp: Date) => {
      mockLabelCalls.push(String(timestamp.getTime()))
      return actual.messageAccessibleLabel(role, timestamp)
    },
  }
})

function makeMessage(i: number, overrides: Partial<Message> = {}): Message {
  return {
    id: String(i),
    role: i % 2 === 1 ? 'assistant' : 'user',
    content: i % 2 === 1 ? `質問${i}です。` : `回答${i}です。`,
    timestamp: new Date(2026, 10, 30, 10, 0, i),
    ...overrides,
  } as Message
}

const endRef = createRef<HTMLDivElement>()
const areaRef = createRef<HTMLDivElement>()

function list(messages: Message[], extra: { isLoading?: boolean } = {}) {
  return (
    <ChatMessageList
      messages={messages}
      isLoading={extra.isLoading ?? false}
      historyLoadError={null}
      historyRetrying={false}
      messagesEndRef={endRef}
      messagesAreaRef={areaRef}
      onRetryHistoryLoad={() => {}}
      // 親は描くたびに新しい関数を渡す
      onQuickSelect={() => {}}
    />
  )
}

describe('メッセージ一覧の描き直し', () => {
  beforeEach(() => {
    mockLabelCalls.length = 0
  })

  it('同じ発言のまま親が描き直されても（入力中など）、発言は描き直さない', () => {
    const messages = [1, 2, 3, 4].map((i) => makeMessage(i))
    const { rerender } = render(list(messages))
    expect(mockLabelCalls).toHaveLength(4)

    mockLabelCalls.length = 0
    for (let i = 0; i < 5; i++) rerender(list(messages))
    rerender(list(messages, { isLoading: true }))
    expect(mockLabelCalls).toHaveLength(0)
    expect(screen.getAllByRole('article')).toHaveLength(4)
  })

  it('発言が1件増えたら、増えた1件だけを描く', () => {
    const messages = [1, 2, 3].map((i) => makeMessage(i))
    const { rerender } = render(list(messages))

    mockLabelCalls.length = 0
    const added = makeMessage(4)
    rerender(list([...messages, added]))
    expect(mockLabelCalls).toEqual([String(added.timestamp.getTime())])
    expect(screen.getAllByRole('article')).toHaveLength(4)
    expect(screen.getByText('回答4です。')).toBeInTheDocument()
  })

  it('同じ id でも中身が変わった発言（作り直された Message）は描き直し、新しい本文を出す', () => {
    const messages = [1, 2].map((i) => makeMessage(i))
    const { rerender } = render(list(messages))

    mockLabelCalls.length = 0
    rerender(list([messages[0], makeMessage(2, { content: '書き直した回答です。' })]))
    expect(mockLabelCalls).toHaveLength(1)
    expect(screen.getByText('書き直した回答です。')).toBeInTheDocument()
    expect(screen.queryByText('回答2です。')).not.toBeInTheDocument()
  })
})

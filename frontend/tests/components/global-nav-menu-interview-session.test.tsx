/** @jest-environment jsdom */

import { act, render } from '@testing-library/react'
import { GlobalNavMenu } from '@/components/layout/GlobalNavMenu'
import { StudentSidebarLayout } from '@/components/layout/StudentSidebarLayout'
import { setInterviewSessionActive } from '@/app/interview/sessionChrome'

jest.mock('next/navigation', () => ({
  usePathname: () => '/interview',
  useRouter: () => ({ push: jest.fn() }),
}))

describe('GlobalNavMenu とAI面接セッションの連動 (#1569)', () => {
  beforeEach(() => {
    setInterviewSessionActive(false)
    // メニューはログイン中の学生にだけ出す（#2222）
    window.localStorage.setItem('user', JSON.stringify({ user_id: 1, email: 's@example.com', name: 'テスト', is_guest: false }))
  })

  afterEach(() => {
    setInterviewSessionActive(false)
    window.localStorage.clear()
  })

  it('セッション画面表示中は共通ヘッダーのメニューと通知を隠す', () => {
    const { queryByLabelText } = render(<StudentSidebarLayout><GlobalNavMenu /></StudentSidebarLayout>)
    expect(queryByLabelText('メニューを開く')).toBeInTheDocument()
    expect(queryByLabelText('通知')).toBeInTheDocument()

    act(() => {
      setInterviewSessionActive(true)
    })

    expect(queryByLabelText('メニューを開く')).not.toBeInTheDocument()
    expect(queryByLabelText('通知')).not.toBeInTheDocument()

    act(() => {
      setInterviewSessionActive(false)
    })

    expect(queryByLabelText('メニューを開く')).toBeInTheDocument()
  })
})

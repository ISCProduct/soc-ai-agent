/**
 * @jest-environment jsdom
 */
/**
 * オンボーディングの面接ステップ完了判定（SOCAIAGENT-744）。
 * 以前は誰も書かない localStorage の interview_session_id を見ていたため、永遠に未完了だった。
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import PageContent from '@/app/onboarding/page-content'
import { authService, type User } from '@/lib/auth'
import { interviewApi } from '@/lib/interview'

jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: jest.fn() }),
}))
jest.mock('@/lib/auth', () => ({
  ...jest.requireActual('@/lib/auth'),
  authService: { getStoredUser: jest.fn(), getUserFetchHeaders: jest.fn(() => ({})) },
}))
jest.mock('@/lib/interview', () => ({
  ...jest.requireActual('@/lib/interview'),
  interviewApi: { listSessions: jest.fn() },
}))

const mockUser = authService.getStoredUser as jest.MockedFunction<typeof authService.getStoredUser>
const mockList = interviewApi.listSessions as jest.MockedFunction<typeof interviewApi.listSessions>

describe('オンボーディングの面接ステップ', () => {
  beforeEach(() => {
    sessionStorage.clear()
    localStorage.clear()
    mockList.mockReset()
    mockUser.mockReturnValue({ user_id: 1 } as User)
  })

  it.each([
    { name: '面接履歴が1件あれば完了', total: 1, done: 1 },
    { name: '面接履歴が0件なら未完了', total: 0, done: 0 },
  ])('$name', async ({ total, done }) => {
    mockList.mockResolvedValue({ sessions: [], total })
    render(<PageContent />)
    await waitFor(() => expect(mockList).toHaveBeenCalledWith(1, 1, 1))
    await waitFor(() => expect(screen.queryAllByText('完了')).toHaveLength(done))
  })

  it('履歴の取得に失敗したら未完了と区別して知らせ、再試行できる', async () => {
    mockList.mockRejectedValueOnce(new Error('network')).mockResolvedValueOnce({ sessions: [], total: 1 })
    render(<PageContent />)
    expect(await screen.findByText(/面接練習の履歴を確認できませんでした/)).toBeInTheDocument()
    expect(screen.queryAllByText('完了')).toHaveLength(0)

    fireEvent.click(screen.getByRole('button', { name: '再試行' }))
    await waitFor(() => expect(screen.queryByText(/面接練習の履歴を確認できませんでした/)).not.toBeInTheDocument())
    expect(screen.getAllByText('完了')).toHaveLength(1)
    expect(mockList).toHaveBeenCalledTimes(2)
  })
})

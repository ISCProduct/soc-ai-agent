/**
 * @jest-environment jsdom
 */
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import CompanyPortalApplicationsPage from '@/app/company-portal/applications/page'
import { companyApplicationService } from '@/lib/company/applications'
import { companyAuthService } from '@/lib/company/auth'
import { useRouter } from 'next/navigation'

jest.mock('next/navigation', () => {
  const router = { replace: jest.fn(), push: jest.fn() }
  return { useRouter: () => router }
})

jest.mock('@/lib/company/auth', () => ({
  isCompanyAuthExpired: (e: unknown) => (e as { status?: number })?.status === 401 || (e as { status?: number })?.status === 403,
  companyAuthService: {
    getStoredUser: () => ({ id: 1 }),
    fetchMe: jest.fn().mockResolvedValue({ role: 'owner', name: '担当' }),
    logout: jest.fn(),
  },
}))

jest.mock('@/lib/company/applications', () => ({
  ALLOWED_TRANSITIONS: {},
  statusLabel: (status: string) => status,
  companyApplicationService: {
    fetchDashboard: jest.fn().mockResolvedValue({ status_counts: { applied: 1, document_screening: 1 } }),
    list: jest.fn(),
    updateStatus: jest.fn(),
  },
}))

const list = companyApplicationService.list as jest.Mock

describe('応募管理', () => {
  it('認証確認が 503 のときはログアウトせず、エラーと再読み込みを出し、再読み込みで復帰する（SOCAIAGENT-1016）', async () => {
    const fetchMe = companyAuthService.fetchMe as jest.Mock
    const router = useRouter() as unknown as { replace: jest.Mock }
    router.replace.mockClear()
    fetchMe.mockRejectedValueOnce({ status: 503 })

    render(<CompanyPortalApplicationsPage />)

    expect(await screen.findByText(/ログイン状態を確認できませんでした/)).toBeInTheDocument()
    expect(router.replace).not.toHaveBeenCalled()
    expect(companyAuthService.logout).not.toHaveBeenCalled()
    expect(list).not.toHaveBeenCalled()

    list.mockResolvedValueOnce({ applications: [], total: 0 })
    fireEvent.click(screen.getByRole('button', { name: '再読み込み' }))
    expect(await screen.findByText('応募はまだありません')).toBeInTheDocument()
  })

  it('認証確認が 401 のときはログアウトしてサインインへ移る（SOCAIAGENT-1016）', async () => {
    const fetchMe = companyAuthService.fetchMe as jest.Mock
    const router = useRouter() as unknown as { replace: jest.Mock }
    router.replace.mockClear()
    fetchMe.mockRejectedValueOnce({ status: 401 })

    render(<CompanyPortalApplicationsPage />)

    await waitFor(() => expect(router.replace).toHaveBeenCalledWith('/company-portal/sign-in'))
    expect(companyAuthService.logout).toHaveBeenCalled()
  })

  it('応募が0件（絞り込みなし）のとき理由と次の操作を表示する（SOCAIAGENT-401）', async () => {
    list.mockResolvedValueOnce({ applications: [], total: 0 })

    render(<CompanyPortalApplicationsPage />)

    expect(await screen.findByText('応募はまだありません')).toBeInTheDocument()
    expect(
      screen.getByText('公開中の求人がないと応募は発生しません。求人を用意するか、学生を探してみてください。'),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '求人を作る' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '学生を探す' })).toBeInTheDocument()
  })

  it('絞り込み中に0件のときは、絞り込み解除を促す文言を表示する（SOCAIAGENT-401）', async () => {
    const initialUrl = window.location.href
    window.history.pushState({}, '', '/company-portal/applications?status=選考中')
    list.mockResolvedValueOnce({ applications: [], total: 0 })

    render(<CompanyPortalApplicationsPage />)

    expect(await screen.findByText('この段階の応募はありません')).toBeInTheDocument()
    expect(screen.getByText('別の段階を選ぶと一覧が切り替わります。')).toBeInTheDocument()

    window.history.pushState({}, '', initialUrl)
  })

  it('古い一覧応答が後から届いても、新しい段階の表示を上書きしない', async () => {
    let resolveApplied: ((value: unknown) => void) | undefined
    let resolveScreening: ((value: unknown) => void) | undefined
    list.mockImplementation(({ status }: { status?: string }) => {
      if (status === 'applied') {
        return new Promise((resolve) => { resolveApplied = resolve })
      }
      if (status === 'document_screening') {
        return new Promise((resolve) => { resolveScreening = resolve })
      }
      return Promise.resolve({ applications: [], total: 0 })
    })

    render(<CompanyPortalApplicationsPage />)

    fireEvent.click(await screen.findByRole('button', { name: '応募済み 1' }))
    fireEvent.click(screen.getByRole('button', { name: '書類選考中 1' }))

    await act(async () => {
      resolveScreening?.({
        applications: [{ id: 2, user_id: 2, student_name: '新しい学生', status: 'document_screening', notes: '', created_at: '2026-11-01T00:00:00Z' }],
        total: 1,
        limit: 30,
        offset: 0,
      })
    })
    expect(await screen.findByText('新しい学生')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '新しい学生の履歴書を見る' })).toBeInTheDocument()

    await act(async () => {
      resolveApplied?.({
        applications: [{ id: 1, user_id: 1, student_name: '古い学生', status: 'applied', notes: '', created_at: '2026-11-01T00:00:00Z' }],
        total: 1,
        limit: 30,
        offset: 0,
      })
    })
    expect(screen.queryByText('古い学生')).not.toBeInTheDocument()
    expect(screen.getByText('新しい学生')).toBeInTheDocument()
  })

  it('ステータス変更後の再取得に失敗してもエラーを残す', async () => {
    const mod = jest.requireMock('@/lib/company/applications') as {
      ALLOWED_TRANSITIONS: Record<string, string[]>
    }
    mod.ALLOWED_TRANSITIONS.applied = ['document_screening']
    const updateStatus = companyApplicationService.updateStatus as jest.Mock
    updateStatus.mockResolvedValue(undefined)
    list.mockReset()
    list
      .mockResolvedValueOnce({
        applications: [{
          id: 1,
          user_id: 1,
          student_name: '応募者',
          status: 'applied',
          notes: '',
          created_at: '2026-11-01T00:00:00Z',
          applied_at: '2026-11-01T00:00:00Z',
          status_updated_at: '2026-11-01T00:00:00Z',
        }],
        total: 1,
      })
      .mockRejectedValueOnce(new Error('取得失敗（テスト）'))

    try {
      render(<CompanyPortalApplicationsPage />)
      fireEvent.click(await screen.findByRole('button', { name: 'document_screening' }))
      expect(await screen.findByText('取得失敗（テスト）')).toBeInTheDocument()
    } finally {
      delete mod.ALLOWED_TRANSITIONS.applied
    }
  })
})

/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import CompanyPortalApplicationsPage from '@/app/company-portal/applications/page'
import { companyApplicationService } from '@/lib/company/applications'

jest.mock('next/navigation', () => {
  const router = { replace: jest.fn(), push: jest.fn() }
  return { useRouter: () => router }
})

jest.mock('@/lib/company/auth', () => ({
  companyAuthService: {
    getStoredUser: () => ({ id: 1 }),
    fetchMe: jest.fn().mockResolvedValue({ role: 'owner', name: '担当' }),
    logout: jest.fn(),
  },
}))

jest.mock('@/lib/company/applications', () => ({
  ALLOWED_TRANSITIONS: { interview_in_progress: ['offered'] },
  statusLabel: (status: string) => (status === 'offered' ? '内定' : status),
  companyApplicationService: {
    fetchDashboard: jest.fn().mockResolvedValue({ status_counts: {} }),
    list: jest.fn(),
    updateStatus: jest.fn(),
  },
}))

const list = companyApplicationService.list as jest.Mock
const updateStatus = companyApplicationService.updateStatus as jest.Mock

const row = {
  id: 7,
  user_id: 1,
  student_name: '内定候補',
  status: 'interview_in_progress',
  notes: '',
  created_at: '2026-11-01T00:00:00Z',
  applied_at: '2026-11-01T00:00:00Z',
  status_updated_at: '2026-11-01T00:00:00Z',
}

describe('内定の確認ダイアログ（SOCAIAGENT-1007）', () => {
  beforeEach(() => {
    list.mockReset()
    list.mockResolvedValue({ applications: [row], total: 1 })
    updateStatus.mockReset()
    updateStatus.mockResolvedValue(undefined)
  })

  it('「内定」を押しただけでは更新せず、確認ダイアログを出す', async () => {
    render(<CompanyPortalApplicationsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '内定' }))

    expect(await screen.findByRole('dialog')).toHaveTextContent('内定候補さんに内定を通知します。学生に通知されます。取り消せません。')
    expect(screen.getByRole('dialog')).toHaveTextContent('内定を通知しますか？')
    expect(updateStatus).not.toHaveBeenCalled()
  })

  it('キャンセルすると更新しない', async () => {
    render(<CompanyPortalApplicationsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '内定' }))
    fireEvent.click(await screen.findByRole('button', { name: '戻る' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(updateStatus).not.toHaveBeenCalled()
  })

  it('確定すると内定に更新する', async () => {
    render(<CompanyPortalApplicationsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '内定' }))
    fireEvent.click(await screen.findByRole('button', { name: '内定を通知する' }))

    await waitFor(() => expect(updateStatus).toHaveBeenCalledWith(7, 'offered'))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('更新に失敗したらダイアログ内に理由を出し、開いたままにする', async () => {
    updateStatus.mockRejectedValueOnce(new Error('更新失敗（テスト）'))
    render(<CompanyPortalApplicationsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '内定' }))
    fireEvent.click(await screen.findByRole('button', { name: '内定を通知する' }))

    expect(await screen.findByText('更新失敗（テスト）')).toBeInTheDocument()
    expect(screen.getByRole('dialog')).toBeInTheDocument()
  })
})

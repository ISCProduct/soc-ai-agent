/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen } from '@testing-library/react'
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
  ALLOWED_TRANSITIONS: {},
  statusLabel: (status: string) => status,
  companyApplicationService: {
    fetchDashboard: jest.fn().mockResolvedValue({ status_counts: {} }),
    list: jest.fn(),
    updateStatus: jest.fn(),
    updateStage: jest.fn(),
    createInterview: jest.fn(),
  },
}))

const list = companyApplicationService.list as jest.Mock
const updateStage = companyApplicationService.updateStage as jest.Mock

const applicant = {
  id: 7,
  user_id: 2,
  student_name: '学生A',
  status: 'applied',
  notes: '',
  created_at: '2026-12-01T00:00:00Z',
  selection_stage: 'screening',
  interviews: [],
}

// 選考ボード（SOCAIAGENT-911）
describe('応募者画面の選考ボード', () => {
  beforeEach(() => {
    list.mockReset()
    updateStage.mockReset()
  })

  it('ステップを進めた後の再取得に失敗しても、エラーを残す', async () => {
    list.mockResolvedValueOnce({ applications: [applicant], total: 1 })
    list.mockRejectedValueOnce(new Error('応募者を取得できませんでした'))
    updateStage.mockResolvedValue({ ...applicant, selection_stage: 'first' })

    render(<CompanyPortalApplicationsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '選考ボード' }))
    fireEvent.click(screen.getByRole('button', { name: '学生Aを一次面接へ進める' }))

    expect(await screen.findByText('応募者を取得できませんでした')).toBeInTheDocument()
    expect(updateStage).toHaveBeenCalledWith(7, 'first')
  })

  it('選考ステップが取れなかったときは、ボードの代わりにエラーを出す', async () => {
    list.mockResolvedValueOnce({ applications: [{ ...applicant, selection_stage: undefined }], total: 1 })

    render(<CompanyPortalApplicationsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '選考ボード' }))

    expect(screen.getByText(/選考ステップを取得できませんでした/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /一次面接へ進める/ })).not.toBeInTheDocument()
  })
})

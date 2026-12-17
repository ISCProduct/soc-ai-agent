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
const updateStatus = companyApplicationService.updateStatus as jest.Mock
const mockedApplications = jest.requireMock('@/lib/company/applications') as { ALLOWED_TRANSITIONS: Record<string, string[]> }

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

  // 不合格は公開日時を決めてから送る（SOCAIAGENT-911）
  it('ボードの不合格は公開日時の確認を経て、公開日時付きで送る', async () => {
    list.mockResolvedValue({ applications: [applicant], total: 1 })
    updateStage.mockResolvedValue({ ...applicant, status: 'rejected', selection_stage: 'rejected' })

    render(<CompanyPortalApplicationsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '選考ボード' }))
    fireEvent.click(screen.getByRole('button', { name: '学生Aを不合格にする' }))
    expect(updateStage).not.toHaveBeenCalled()

    fireEvent.change(screen.getByLabelText(/学生への公開日時/), { target: { value: '2099-01-01T10:00' } })
    fireEvent.click(screen.getByRole('button', { name: '不合格にする' }))
    expect(screen.getByText('公開日時は14日以内にしてください')).toBeInTheDocument()
    expect(updateStage).not.toHaveBeenCalled()

    const at = new Date(Date.now() + 2 * 24 * 60 * 60 * 1000)
    at.setSeconds(0, 0)
    const pad = (n: number) => String(n).padStart(2, '0')
    const local = `${at.getFullYear()}-${pad(at.getMonth() + 1)}-${pad(at.getDate())}T${pad(at.getHours())}:${pad(at.getMinutes())}`
    fireEvent.change(screen.getByLabelText(/学生への公開日時/), { target: { value: local } })
    fireEvent.click(screen.getByRole('button', { name: '不合格にする' }))

    await waitFor(() => expect(updateStage).toHaveBeenCalledWith(7, 'rejected', at.toISOString()))
    expect(await screen.findByText(/公開日時に結果が届きます/)).toBeInTheDocument()
  })

  it('一覧の「不採用」も同じ確認を経て、選考ステータスの API に公開日時を送る', async () => {
    mockedApplications.ALLOWED_TRANSITIONS.applied = ['rejected']
    list.mockResolvedValue({ applications: [applicant], total: 1 })
    updateStatus.mockReset()
    updateStatus.mockResolvedValue({ ...applicant, status: 'rejected' })
    // 日付をまたいでも落ちないよう、基準の時刻を固定する（翌日の10時を見る）
    const base = new Date()
    try {
      render(<CompanyPortalApplicationsPage />)
      fireEvent.click(await screen.findByRole('button', { name: 'rejected' }))
      expect(updateStatus).not.toHaveBeenCalled()
      fireEvent.click(screen.getByRole('button', { name: '不合格にする' }))
      await waitFor(() => expect(updateStatus).toHaveBeenCalledTimes(1))
      const [id, next, opts] = updateStatus.mock.calls[0] as [number, string, { resultDiscloseAt: string }]
      expect([id, next]).toEqual([7, 'rejected'])
      // 既定は翌日の10時
      const d = new Date(opts.resultDiscloseAt)
      const tomorrow = new Date(base)
      tomorrow.setDate(tomorrow.getDate() + 1)
      const dayAfter = new Date(base)
      dayAfter.setDate(dayAfter.getDate() + 2)
      // 描画の直前に日付が変わった場合だけ翌々日になりうる
      expect([tomorrow.getDate(), dayAfter.getDate()]).toContain(d.getDate())
      expect([d.getHours(), d.getMinutes()]).toEqual([10, 0])
      expect(await screen.findByText(/公開日時に結果が届きます/)).toBeInTheDocument()
    } finally {
      delete mockedApplications.ALLOWED_TRANSITIONS.applied
    }
  })

  it('送信に失敗したらダイアログの中に理由を出し、閉じず、連打しても1回だけ送る', async () => {
    list.mockResolvedValue({ applications: [applicant], total: 1 })
    let fail: (e: Error) => void = () => {}
    updateStage.mockReturnValue(new Promise((_, reject) => { fail = reject }))

    render(<CompanyPortalApplicationsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '選考ボード' }))
    fireEvent.click(screen.getByRole('button', { name: '学生Aを不合格にする' }))
    const listCalls = list.mock.calls.length
    const submit = screen.getByRole('button', { name: '不合格にする' })
    fireEvent.click(submit)
    fireEvent.click(submit)
    fail(new Error('結果の公開日時は14日以内にしてください'))

    expect(await screen.findByText('結果の公開日時は14日以内にしてください')).toBeInTheDocument()
    expect(updateStage).toHaveBeenCalledTimes(1)
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(screen.queryByText(/公開日時に結果が届きます/)).not.toBeInTheDocument()
    expect(list.mock.calls.length).toBe(listCalls)
  })

  it('公開日時を今にしたら、通知したと知らせる', async () => {
    list.mockResolvedValue({ applications: [applicant], total: 1 })
    updateStage.mockResolvedValue({ ...applicant, status: 'rejected', selection_stage: 'rejected' })
    const now = new Date()
    const pad = (n: number) => String(n).padStart(2, '0')
    const local = `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}T${pad(now.getHours())}:${pad(now.getMinutes())}`

    render(<CompanyPortalApplicationsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '選考ボード' }))
    fireEvent.click(screen.getByRole('button', { name: '学生Aを不合格にする' }))
    fireEvent.change(screen.getByLabelText(/学生への公開日時/), { target: { value: local } })
    fireEvent.click(screen.getByRole('button', { name: '不合格にする' }))
    expect(await screen.findByText('学生Aを不合格にし、学生に結果を通知しました。')).toBeInTheDocument()
  })

  it('公開日時前の不採用には、企業側に公開日時を出す', async () => {
    const at = new Date(Date.now() + 24 * 60 * 60 * 1000).toISOString()
    list.mockResolvedValue({
      applications: [{ ...applicant, status: 'rejected', selection_stage: 'rejected', result_disclose_at: at }],
      total: 1,
    })
    render(<CompanyPortalApplicationsPage />)
    expect(await screen.findByText(/学生への公開：/)).toBeInTheDocument()
  })

  it('公開日時を過ぎた不採用には、公開日時を出さない', async () => {
    const at = new Date(Date.now() - 60 * 1000).toISOString()
    list.mockResolvedValue({
      applications: [{ ...applicant, status: 'rejected', selection_stage: 'rejected', result_disclose_at: at }],
      total: 1,
    })
    render(<CompanyPortalApplicationsPage />)
    expect(await screen.findByText('学生A')).toBeInTheDocument()
    expect(screen.queryByText(/学生への公開：/)).not.toBeInTheDocument()
  })

  it('選考ステップが取れなかったときは、ボードの代わりにエラーを出す', async () => {
    list.mockResolvedValueOnce({ applications: [{ ...applicant, selection_stage: undefined }], total: 1 })

    render(<CompanyPortalApplicationsPage />)
    fireEvent.click(await screen.findByRole('button', { name: '選考ボード' }))

    expect(screen.getByText(/選考ステップを取得できませんでした/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /一次面接へ進める/ })).not.toBeInTheDocument()
  })
})

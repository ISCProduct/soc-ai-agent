/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { SchedulingDialog } from '@/components/company-portal/SchedulingDialog'
import { companySchedulingService } from '@/lib/company/scheduling'

jest.mock('@/lib/company/scheduling', () => {
  const actual = jest.requireActual('@/lib/company/scheduling')
  return {
    ...actual,
    companySchedulingService: { create: jest.fn(), latest: jest.fn(), interviewers: jest.fn(), hours: jest.fn(), saveHours: jest.fn() },
  }
})

const service = companySchedulingService as jest.Mocked<typeof companySchedulingService>

const renderDialog = (onCreated = jest.fn()) =>
  render(
    <SchedulingDialog applicationId={100} studentLabel="山田" defaultStage="second" myUserId={7} onClose={jest.fn()} onCreated={onCreated} />,
  )

// SOCAIAGENT-923: 企業が面接の日程調整を始める
describe('SchedulingDialog', () => {
  beforeEach(() => {
    jest.resetAllMocks()
    service.interviewers.mockResolvedValue([
      { id: 7, name: '面接官A', connected: true },
      { id: 8, name: '面接官B', connected: false },
    ])
    service.latest.mockResolvedValue(null)
  })

  it('連携済みの自分を選んだ状態で開き、未連携の面接官は選べない', async () => {
    renderDialog()
    expect(await screen.findByRole('checkbox', { name: '面接官A' })).toBeChecked()
    expect(screen.getByRole('checkbox', { name: '面接官B（Google カレンダー未連携）' })).toBeDisabled()
  })

  it('期間を日本時間で送り、作れたら件数を返す', async () => {
    const onCreated = jest.fn()
    service.create.mockResolvedValue({ id: 1, stage: 'second', duration_min: 60, status: 'open', interviewer_ids: [7], slots: [], created_at: '' })
    renderDialog(onCreated)
    await screen.findByRole('checkbox', { name: '面接官A' })
    fireEvent.change(screen.getByLabelText(/開始日/), { target: { value: '2027-01-04' } })
    fireEvent.change(screen.getByLabelText(/終了日/), { target: { value: '2027-01-08' } })
    fireEvent.click(screen.getByRole('button', { name: '候補を作って学生に送る' }))
    await waitFor(() => expect(onCreated).toHaveBeenCalled())
    expect(service.create).toHaveBeenCalledWith(100, {
      stage: 'second',
      duration_min: 60,
      window_from: '2027-01-04T00:00:00+09:00',
      window_to: '2027-01-08T15:00:00.000Z',
      interviewer_ids: [7],
    })
  })

  it('作れなかった理由をダイアログの中に出す', async () => {
    service.create.mockRejectedValue(new Error('期間内に、面接官全員が空いている時間がありません。'))
    renderDialog()
    await screen.findByRole('checkbox', { name: '面接官A' })
    fireEvent.click(screen.getByRole('button', { name: '候補を作って学生に送る' }))
    expect(await screen.findByText('期間内に、面接官全員が空いている時間がありません。')).toBeInTheDocument()
  })

  it('終了日が開始日より前なら送れない', async () => {
    renderDialog()
    await screen.findByRole('checkbox', { name: '面接官A' })
    fireEvent.change(screen.getByLabelText(/開始日/), { target: { value: '2027-01-08' } })
    fireEvent.change(screen.getByLabelText(/終了日/), { target: { value: '2027-01-04' } })
    expect(screen.getByText('終了日は開始日以降にしてください')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '候補を作って学生に送る' })).toBeDisabled()
  })

  it('回答待ちの日程調整があれば知らせる', async () => {
    service.latest.mockResolvedValue({ id: 1, stage: 'first', duration_min: 60, status: 'open', interviewer_ids: [7], slots: [{ id: 1, start_at: '', end_at: '' }], created_at: '' })
    renderDialog()
    expect(await screen.findByText(/学生の回答待ちです/)).toBeInTheDocument()
  })

  it('取得に失敗したら再読み込みできる', async () => {
    service.interviewers.mockRejectedValueOnce(new Error('x'))
    renderDialog()
    fireEvent.click(await screen.findByRole('button', { name: '再読み込み' }))
    expect(await screen.findByRole('checkbox', { name: '面接官A' })).toBeInTheDocument()
  })
})

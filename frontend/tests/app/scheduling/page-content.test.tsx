/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import PageContent from '@/app/scheduling/[token]/page-content'
import { SchedulingError, schedulingService, type StudentScheduling } from '@/lib/scheduling'

jest.mock('@/lib/scheduling', () => {
  const actual = jest.requireActual('@/lib/scheduling')
  return { ...actual, schedulingService: { get: jest.fn(), confirm: jest.fn() } }
})

const service = schedulingService as jest.Mocked<typeof schedulingService>

const open: StudentScheduling = {
  company_name: 'サンプル株式会社',
  stage: 'first',
  duration_min: 60,
  status: 'open',
  slots: [
    { id: 1, start_at: '2027-01-04T00:00:00Z', end_at: '2027-01-04T01:00:00Z' },
    { id: 2, start_at: '2027-01-05T00:00:00Z', end_at: '2027-01-05T01:00:00Z' },
  ],
}

// SOCAIAGENT-923: 学生が面接の日時を選ぶ
describe('面接の日時を選ぶ画面', () => {
  beforeEach(() => jest.resetAllMocks())

  it('候補を日ごとに出し、選んでから確定する', async () => {
    service.get.mockResolvedValue(open)
    service.confirm.mockResolvedValue({ ...open, status: 'confirmed', slots: [], confirmed_slot: open.slots[1] })
    render(<PageContent token="tok" />)
    expect(screen.getByRole('status', { name: '面接の候補日時を読み込み中' })).toBeInTheDocument()
    expect(await screen.findByText('サンプル株式会社 の一次面接（60分）')).toBeInTheDocument()
    expect(screen.getByText('1/4（月）')).toBeInTheDocument()
    const button = screen.getByRole('button', { name: 'この日時で確定する' })
    expect(button).toBeDisabled()
    fireEvent.click(screen.getAllByRole('radio')[1])
    fireEvent.click(button)
    await waitFor(() => expect(service.confirm).toHaveBeenCalledWith('tok', 2))
    expect(await screen.findByText('面接の日時が確定しました。')).toBeInTheDocument()
    expect(screen.getByText('1/5（火） 09:00〜10:00')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '選考管理で参加リンクを見る' })).toHaveAttribute('href', '/applications')
  })

  it('埋まっていたら理由を出し、候補を読み直す', async () => {
    service.get.mockResolvedValueOnce(open).mockResolvedValueOnce({ ...open, slots: [open.slots[1]] })
    service.confirm.mockRejectedValue(new SchedulingError('選んだ日時は面接官の予定が入ったため選べなくなりました。別の候補を選んでください', 409))
    render(<PageContent token="tok" />)
    fireEvent.click((await screen.findAllByRole('radio'))[0])
    fireEvent.click(screen.getByRole('button', { name: 'この日時で確定する' }))
    expect(await screen.findByText(/面接官の予定が入ったため/)).toBeInTheDocument()
    await waitFor(() => expect(screen.getAllByRole('radio')).toHaveLength(1))
    expect(screen.getByRole('button', { name: 'この日時で確定する' })).toBeDisabled()
  })

  it('本人の応募でない・無いリンクは見つからないと出し、再読み込みは出さない', async () => {
    service.get.mockRejectedValue(new SchedulingError('x', 404))
    render(<PageContent token="tok" />)
    expect(await screen.findByText('日程調整が見つかりません')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '再読み込み' })).not.toBeInTheDocument()
  })

  it('取得に失敗したら再読み込みできる', async () => {
    service.get.mockRejectedValueOnce(new SchedulingError('x', 502)).mockResolvedValueOnce(open)
    render(<PageContent token="tok" />)
    fireEvent.click(await screen.findByRole('button', { name: '再読み込み' }))
    expect(await screen.findByRole('button', { name: 'この日時で確定する' })).toBeInTheDocument()
  })

  it('候補がすべて過ぎたら次にすることを出す', async () => {
    service.get.mockResolvedValue({ ...open, status: 'expired', slots: [] })
    render(<PageContent token="tok" />)
    expect(await screen.findByText('候補の日時がすべて過ぎました。')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '選考管理を開く' })).toBeInTheDocument()
  })
})

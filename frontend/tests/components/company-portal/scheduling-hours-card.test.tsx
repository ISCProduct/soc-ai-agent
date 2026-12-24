/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { SchedulingHoursCard } from '@/components/company-portal/SchedulingHoursCard'
import { companySchedulingService } from '@/lib/company/scheduling'

jest.mock('@/lib/company/scheduling', () => {
  const actual = jest.requireActual('@/lib/company/scheduling')
  return { ...actual, companySchedulingService: { hours: jest.fn(), saveHours: jest.fn() } }
})

const service = companySchedulingService as jest.Mocked<typeof companySchedulingService>
const weekday = { weekdays: [1, 2, 3, 4, 5], start: '09:00', end: '18:00', time_zone: 'Asia/Tokyo' }

// SOCAIAGENT-923: 面接を入れてよい時間帯
describe('SchedulingHoursCard', () => {
  beforeEach(() => {
    jest.resetAllMocks()
    service.hours.mockResolvedValue(weekday)
  })

  it('管理者は曜日と時間を変えて保存できる', async () => {
    service.saveHours.mockImplementation(async (h) => h)
    render(<SchedulingHoursCard isOwner />)
    fireEvent.click(await screen.findByRole('checkbox', { name: '土' }))
    fireEvent.change(screen.getByLabelText('終了'), { target: { value: '17:00' } })
    fireEvent.click(screen.getByRole('button', { name: '時間帯を保存' }))
    await waitFor(() =>
      expect(service.saveHours).toHaveBeenCalledWith({ weekdays: [1, 2, 3, 4, 5, 6], start: '09:00', end: '17:00', time_zone: 'Asia/Tokyo' }),
    )
    expect(await screen.findByText('面接を入れてよい時間帯を保存しました。')).toBeInTheDocument()
  })

  it('開始が終了以降なら保存できない', async () => {
    render(<SchedulingHoursCard isOwner />)
    fireEvent.change(await screen.findByLabelText('開始'), { target: { value: '19:00' } })
    expect(screen.getByText('終了の時刻は開始より後にしてください')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '時間帯を保存' })).toBeDisabled()
  })

  it('担当者は見るだけ', async () => {
    render(<SchedulingHoursCard isOwner={false} />)
    expect(await screen.findByRole('checkbox', { name: '月' })).toBeDisabled()
    expect(screen.queryByRole('button', { name: '時間帯を保存' })).not.toBeInTheDocument()
    expect(screen.getByText('時間帯の変更は管理者のみ行えます。')).toBeInTheDocument()
  })
})

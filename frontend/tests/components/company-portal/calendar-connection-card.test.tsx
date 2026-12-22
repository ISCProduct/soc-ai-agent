/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { CalendarConnectionCard } from '@/components/company-portal/CalendarConnectionCard'
import { companyCalendarService } from '@/lib/company/calendar'

jest.mock('@/lib/company/calendar', () => {
  const actual = jest.requireActual('@/lib/company/calendar')
  return {
    ...actual,
    companyCalendarService: { list: jest.fn(), startUrl: jest.fn(), disconnect: jest.fn() },
  }
})

const service = companyCalendarService as jest.Mocked<typeof companyCalendarService>

const notConnected = [
  { provider: 'google' as const, available: true, connected: false },
  { provider: 'microsoft' as const, available: false, connected: false },
]

// SOCAIAGENT-923: 面接官本人のカレンダー連携
describe('CalendarConnectionCard', () => {
  beforeEach(() => {
    jest.resetAllMocks()
    window.history.replaceState(null, '', '/company-portal/settings')
  })

  it('未連携なら連携ボタン、Outlook は準備中と出す', async () => {
    service.list.mockResolvedValue(notConnected)
    render(<CalendarConnectionCard />)
    expect(screen.getByRole('status', { name: 'カレンダー連携の状態を読み込み中' })).toBeInTheDocument()
    expect(await screen.findByRole('button', { name: 'Google カレンダーと連携する' })).toBeEnabled()
    expect(screen.getByText('準備中です')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Outlook/ })).not.toBeInTheDocument()
  })

  it('取得に失敗したら理由と再読み込みを出し、再読み込みで表示する', async () => {
    service.list.mockRejectedValueOnce(new Error('x')).mockResolvedValueOnce(notConnected)
    render(<CalendarConnectionCard />)
    expect(await screen.findByText('カレンダー連携の状態を取得できませんでした')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '再読み込み' }))
    expect(await screen.findByRole('button', { name: 'Google カレンダーと連携する' })).toBeInTheDocument()
  })

  it('連携を始められなかったら理由を出して、もう一度押せる', async () => {
    service.list.mockResolvedValue(notConnected)
    service.startUrl.mockRejectedValue(new Error('連携の開始に失敗しました'))
    render(<CalendarConnectionCard />)
    fireEvent.click(await screen.findByRole('button', { name: 'Google カレンダーと連携する' }))
    expect(await screen.findByText('連携の開始に失敗しました')).toBeInTheDocument()
    expect(service.startUrl).toHaveBeenCalledWith('google')
    expect(screen.getByRole('button', { name: 'Google カレンダーと連携する' })).toBeEnabled()
  })

  it('連携の画面から戻ったら結果を出し、クエリを消す', async () => {
    window.history.replaceState(null, '', '/company-portal/settings?calendar_error=scope_missing')
    service.list.mockResolvedValue(notConnected)
    render(<CalendarConnectionCard />)
    expect(await screen.findByText(/両方を許可してください/)).toBeInTheDocument()
    expect(window.location.search).toBe('')
  })

  it('解除は確認してから行い、状態を読み直す', async () => {
    service.list
      .mockResolvedValueOnce([{ provider: 'google', available: true, connected: true, connected_at: '2026-12-01T00:00:00Z' }, notConnected[1]])
      .mockResolvedValueOnce(notConnected)
    service.disconnect.mockResolvedValue()
    render(<CalendarConnectionCard />)
    expect(await screen.findByText('連携済み（2026/12/01）')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '連携を解除' }))
    const dialog = screen.getByRole('dialog')
    expect(service.disconnect).not.toHaveBeenCalled()
    fireEvent.click(within(dialog).getByRole('button', { name: '連携を解除' }))
    await waitFor(() => expect(service.disconnect).toHaveBeenCalledWith('google'))
    expect(await screen.findByText('Google カレンダーの連携を解除しました。')).toBeInTheDocument()
    expect(await screen.findByRole('button', { name: 'Google カレンダーと連携する' })).toBeInTheDocument()
  })
})

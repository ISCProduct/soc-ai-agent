/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, within } from '@testing-library/react'
import SchedulePage from '@/app/schedule/page-content'

jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: jest.fn(), replace: jest.fn() }),
}))

jest.mock('@/lib/auth', () => ({
  authService: {
    getStoredUser: () => ({ user_id: 1, is_guest: false }),
    getUserFetchHeaders: () => ({}),
  },
}))

const originalFetch = global.fetch
afterEach(() => {
  global.fetch = originalFetch
})

// 今月の d 日（UTC 03:00。日本時間でも UTC でも同じ日になる）
const now = new Date()
const dayIso = (d: number) => new Date(Date.UTC(now.getFullYear(), now.getMonth(), d, 3, 0)).toISOString()
const label = (d: number) => `${now.getFullYear()}年${now.getMonth() + 1}月${d}日`

function mockSchedule(events: unknown[]) {
  global.fetch = jest.fn().mockImplementation(async () => ({ ok: true, status: 200, json: async () => events })) as unknown as typeof fetch
}

// #2215: カレンダーの日付と予定を、キーボードでも操作できるようにする
describe('予定画面のカレンダーのキーボード操作', () => {
  it('日付はボタンで、名前に年月日と「予定を追加」がある。押すと、その日の予定の追加を開く', async () => {
    mockSchedule([])
    render(<SchedulePage />)
    const button = await screen.findByRole('button', { name: `${label(13)}、予定を追加` })
    expect(button.tagName).toBe('BUTTON')

    fireEvent.click(button)
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText('イベントを追加')).toBeInTheDocument()
    const pad = (n: number) => String(n).padStart(2, '0')
    expect(within(dialog).getByDisplayValue(`${now.getFullYear()}-${pad(now.getMonth() + 1)}-13T10:00`)).toBeInTheDocument()
  })

  it('今日の日付のボタンだけに aria-current="date" がある', async () => {
    mockSchedule([])
    render(<SchedulePage />)
    const today = await screen.findByRole('button', { name: `${label(now.getDate())}、予定を追加` })
    expect(today).toHaveAttribute('aria-current', 'date')
    const current = screen.getAllByRole('button').filter((el) => el.getAttribute('aria-current') === 'date')
    expect(current).toEqual([today])
  })

  it('予定の帯はボタンで、名前に企業名と種類がある。押すと、追加ではなくその予定の編集を開く', async () => {
    mockSchedule([{ id: 7, user_id: 1, company_name: 'A社', stage: '1次面接', title: '技術面接', scheduled_at: dayIso(10), notes: '' }])
    render(<SchedulePage />)
    const band = await screen.findByRole('button', { name: 'A社、1次面接（技術面接）、予定を編集' })
    expect(band.tagName).toBe('BUTTON')

    fireEvent.click(band)
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText('イベントを編集')).toBeInTheDocument()
    expect(within(dialog).getByDisplayValue('A社')).toBeInTheDocument()
  })

  it('帯の名前は、題名が無ければ企業名と種類だけにする', async () => {
    mockSchedule([{ id: 8, user_id: 1, company_name: 'B社', stage: '内定', title: '', scheduled_at: dayIso(11), notes: '' }])
    render(<SchedulePage />)
    expect(await screen.findByRole('button', { name: 'B社、内定、予定を編集' })).toBeInTheDocument()
  })
})

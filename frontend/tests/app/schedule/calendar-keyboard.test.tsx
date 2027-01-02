/**
 * @jest-environment jsdom
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import SchedulePage from '@/app/schedule/page-content'
import { fixDate } from '../../env/fix-date'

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
beforeEach(() => fixDate(now))
afterEach(() => {
  global.fetch = originalFetch
  jest.useRealTimers()
})

// 固定した月の d 日（UTC 03:00。日本時間でも UTC でも同じ日になる）
const now = new Date('2027-01-15T12:00:00+09:00')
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

// SOCAIAGENT-837: 日付のボタンで Tab が止まるのは月の中で1日だけにし、ほかの日へは矢印キーなどで移る
describe('予定画面のカレンダーの矢印キーでの移動', () => {
  const dateLabel = (d: Date) => `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日、予定を追加`
  const dayButtons = () => screen.getAllByRole('button', { name: /^\d+年\d+月\d+日、予定を追加$/ })
  const monthHeading = (d: Date) => `${d.getFullYear()}年${d.getMonth() + 1}月`
  const today = () => new Date(now.getFullYear(), now.getMonth(), now.getDate())
  const offset = (base: Date, days: number) => new Date(base.getFullYear(), base.getMonth(), base.getDate() + days)

  async function focusToday() {
    const button = await screen.findByRole('button', { name: dateLabel(today()) })
    button.focus()
    return button
  }

  it('日付のボタンのうち Tab で止まる（tabIndex=0）のは今日だけで、ほかは -1', async () => {
    mockSchedule([])
    render(<SchedulePage />)
    const todayButton = await screen.findByRole('button', { name: dateLabel(today()) })
    const tabbable = dayButtons().filter((b) => b.tabIndex === 0)
    expect(tabbable).toEqual([todayButton])
    expect(dayButtons().filter((b) => b.tabIndex === -1)).toHaveLength(dayButtons().length - 1)
  })

  it('今日の無い月を開くと、1日が Tab で止まる', async () => {
    mockSchedule([])
    render(<SchedulePage />)
    await screen.findByRole('button', { name: dateLabel(today()) })
    fireEvent.click(screen.getByRole('button', { name: '次の月' }))
    const first = new Date(now.getFullYear(), now.getMonth() + 1, 1)
    expect(dayButtons().filter((b) => b.tabIndex === 0)).toEqual([screen.getByRole('button', { name: dateLabel(first) })])
  })

  it.each([
    ['ArrowRight', 1],
    ['ArrowLeft', -1],
    ['ArrowDown', 7],
    ['ArrowUp', -7],
  ])('%s で %i 日先の日付へフォーカスが移り、その日だけが Tab で止まる', async (key, days) => {
    mockSchedule([])
    render(<SchedulePage />)
    const start = await focusToday()
    fireEvent.keyDown(start, { key })

    const target = offset(today(), days)
    await waitFor(() => expect(screen.getByRole('button', { name: dateLabel(target) })).toHaveFocus())
    expect(screen.getByRole('heading', { name: monthHeading(target) })).toBeInTheDocument()
    expect(dayButtons().filter((b) => b.tabIndex === 0)).toEqual([screen.getByRole('button', { name: dateLabel(target) })])
  })

  it('Home・End で、その週の日曜・土曜へ移る', async () => {
    mockSchedule([])
    render(<SchedulePage />)
    const start = await focusToday()
    fireEvent.keyDown(start, { key: 'End' })
    const saturday = offset(today(), 6 - today().getDay())
    await waitFor(() => expect(screen.getByRole('button', { name: dateLabel(saturday) })).toHaveFocus())

    fireEvent.keyDown(document.activeElement as Element, { key: 'Home' })
    const sunday = offset(saturday, -6)
    await waitFor(() => expect(screen.getByRole('button', { name: dateLabel(sunday) })).toHaveFocus())
  })

  it('↑を5回押すと前の月へ移り、月の見出しも変わる（月をまたいでもフォーカスを失わない）', async () => {
    mockSchedule([])
    render(<SchedulePage />)
    await focusToday()
    let target = today()
    for (let i = 0; i < 5; i++) {
      target = offset(target, -7)
      fireEvent.keyDown(document.activeElement as Element, { key: 'ArrowUp' })
      const expected = target
      await waitFor(() => expect(screen.getByRole('button', { name: dateLabel(expected) })).toHaveFocus())
    }
    expect(target.getMonth()).not.toBe(now.getMonth())
    expect(screen.getByRole('heading', { name: monthHeading(target) })).toBeInTheDocument()
  })

  it('PageDown・PageUp で、次・前の月の同じ日（無ければ月末）へ移る', async () => {
    mockSchedule([])
    render(<SchedulePage />)
    const start = await focusToday()
    fireEvent.keyDown(start, { key: 'PageDown' })
    const lastOfNext = new Date(now.getFullYear(), now.getMonth() + 2, 0).getDate()
    const next = new Date(now.getFullYear(), now.getMonth() + 1, Math.min(now.getDate(), lastOfNext))
    await waitFor(() => expect(screen.getByRole('button', { name: dateLabel(next) })).toHaveFocus())
    expect(screen.getByRole('heading', { name: monthHeading(next) })).toBeInTheDocument()

    fireEvent.keyDown(document.activeElement as Element, { key: 'PageUp' })
    const lastOfThis = new Date(now.getFullYear(), now.getMonth() + 1, 0).getDate()
    const back = new Date(now.getFullYear(), now.getMonth(), Math.min(next.getDate(), lastOfThis))
    await waitFor(() => expect(screen.getByRole('button', { name: dateLabel(back) })).toHaveFocus())
  })

  it('扱わないキー（Enter など）では移らず、既定の動きも止めない', async () => {
    mockSchedule([])
    render(<SchedulePage />)
    const start = await focusToday()
    const notPrevented = fireEvent.keyDown(start, { key: 'Enter' })
    expect(notPrevented).toBe(true)
    expect(start).toHaveFocus()
  })

  it('矢印キーで移ったときは、既定の動き（画面のスクロール）を止める', async () => {
    mockSchedule([])
    render(<SchedulePage />)
    const start = await focusToday()
    expect(fireEvent.keyDown(start, { key: 'ArrowDown' })).toBe(false)
  })

  it('土曜で End を押しても（移り先が同じ日）、後で月を切り替えたときにフォーカスを日付へ奪わない', async () => {
    mockSchedule([])
    render(<SchedulePage />)
    const start = await focusToday()
    fireEvent.keyDown(start, { key: 'End' })
    const saturday = offset(today(), 6 - today().getDay())
    const saturdayButton = await screen.findByRole('button', { name: dateLabel(saturday) })
    await waitFor(() => expect(saturdayButton).toHaveFocus())

    // 土曜でもう一度 End。既定の動きは止めるが、ほかは何も変えない
    expect(fireEvent.keyDown(saturdayButton, { key: 'End' })).toBe(false)
    expect(saturdayButton).toHaveFocus()

    const nextMonth = screen.getByRole('button', { name: '次の月' })
    nextMonth.focus()
    fireEvent.click(nextMonth)
    await screen.findByRole('heading', { name: monthHeading(new Date(saturday.getFullYear(), saturday.getMonth() + 1, 1)) })
    expect(nextMonth).toHaveFocus()
  })

  it('予定の帯は、これまでどおり Tab で止まる', async () => {
    mockSchedule([{ id: 7, user_id: 1, company_name: 'A社', stage: '1次面接', title: '', scheduled_at: dayIso(10), notes: '' }])
    render(<SchedulePage />)
    const band = await screen.findByRole('button', { name: 'A社、1次面接、予定を編集' })
    expect(band.tabIndex).toBe(0)
  })
})

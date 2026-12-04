import { calendarKeyTarget } from '@/lib/schedule-calendar-keys'

// SOCAIAGENT-837: 月のカレンダーで、キーを押したときに移る先の日
const ymd = (d: Date | null) => (d ? `${d.getFullYear()}-${d.getMonth() + 1}-${d.getDate()}` : null)

describe('calendarKeyTarget', () => {
  // 2026-12-16 は水曜
  const wed = new Date(2026, 11, 16)

  it.each([
    ['ArrowLeft', '2026-12-15'],
    ['ArrowRight', '2026-12-17'],
    ['ArrowUp', '2026-12-9'],
    ['ArrowDown', '2026-12-23'],
    ['Home', '2026-12-13'],
    ['End', '2026-12-19'],
    ['PageUp', '2026-11-16'],
    ['PageDown', '2027-1-16'],
  ])('%s は %s へ移る', (key, expected) => {
    expect(ymd(calendarKeyTarget(wed, key))).toBe(expected)
  })

  it('月・年の境をまたぐ', () => {
    expect(ymd(calendarKeyTarget(new Date(2026, 11, 1), 'ArrowLeft'))).toBe('2026-11-30')
    expect(ymd(calendarKeyTarget(new Date(2026, 11, 31), 'ArrowRight'))).toBe('2027-1-1')
    expect(ymd(calendarKeyTarget(new Date(2026, 11, 3), 'ArrowUp'))).toBe('2026-11-26')
    expect(ymd(calendarKeyTarget(new Date(2026, 11, 29), 'ArrowDown'))).toBe('2027-1-5')
  })

  it('Home・End は、日曜・土曜ならその日のまま', () => {
    expect(ymd(calendarKeyTarget(new Date(2026, 11, 13), 'Home'))).toBe('2026-12-13')
    expect(ymd(calendarKeyTarget(new Date(2026, 11, 19), 'End'))).toBe('2026-12-19')
  })

  it('PageUp・PageDown で同じ日が無い月なら、月末にする', () => {
    expect(ymd(calendarKeyTarget(new Date(2026, 2, 31), 'PageUp'))).toBe('2026-2-28')
    expect(ymd(calendarKeyTarget(new Date(2028, 0, 31), 'PageDown'))).toBe('2028-2-29')
    expect(ymd(calendarKeyTarget(new Date(2026, 9, 31), 'PageDown'))).toBe('2026-11-30')
  })

  it('扱わないキーは null', () => {
    expect(calendarKeyTarget(wed, 'Enter')).toBeNull()
    expect(calendarKeyTarget(wed, 'Tab')).toBeNull()
    expect(calendarKeyTarget(wed, 'a')).toBeNull()
  })
})

/**
 * 選考スケジュールの月のカレンダーで、キーを押したときに移る先の日（SOCAIAGENT-837）。
 * WAI-ARIA の日付選び（datepicker）の表と同じ動きにする。
 * - ←・→：前・次の日
 * - ↑・↓：前・次の週の同じ曜日
 * - Home・End：その週の日曜・土曜
 * - PageUp・PageDown：前・次の月の同じ日（その月に無い日なら月末）
 * 月をまたいだ先も返す。扱わないキーは null。
 */
export function calendarKeyTarget(day: Date, key: string): Date | null {
  const y = day.getFullYear()
  const m = day.getMonth()
  const d = day.getDate()
  switch (key) {
    case 'ArrowLeft':
      return new Date(y, m, d - 1)
    case 'ArrowRight':
      return new Date(y, m, d + 1)
    case 'ArrowUp':
      return new Date(y, m, d - 7)
    case 'ArrowDown':
      return new Date(y, m, d + 7)
    case 'Home':
      return new Date(y, m, d - day.getDay())
    case 'End':
      return new Date(y, m, d + (6 - day.getDay()))
    case 'PageUp':
      return sameDayInMonth(y, m - 1, d)
    case 'PageDown':
      return sameDayInMonth(y, m + 1, d)
    default:
      return null
  }
}

/** 指定した月の同じ日。その月に無い日（31日など）なら月末にする */
function sameDayInMonth(year: number, month: number, day: number): Date {
  const lastDay = new Date(year, month + 1, 0).getDate()
  return new Date(year, month, Math.min(day, lastDay))
}

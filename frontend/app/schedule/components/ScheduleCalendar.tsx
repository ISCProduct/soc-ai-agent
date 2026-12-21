import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { Box, IconButton, Stack, Tooltip, Typography } from '@mui/material'
import ChevronLeftIcon from '@mui/icons-material/ChevronLeft'
import ChevronRightIcon from '@mui/icons-material/ChevronRight'
import { UI } from '@/lib/design/tokens'
import { TOUCH_TARGET_MIN } from '@/lib/student-theme'
import { calendarKeyTarget } from '@/lib/schedule-calendar-keys'
import { stageColor, stageShort } from '../schedule-stage'
import type { ScheduleEvent } from '../types'

function getDaysInMonth(year: number, month: number): Date[] {
  const days: Date[] = []
  const date = new Date(year, month, 1)
  while (date.getMonth() === month) {
    days.push(new Date(date))
    date.setDate(date.getDate() + 1)
  }
  return days
}

function getCalendarGrid(year: number, month: number): (Date | null)[][] {
  const days = getDaysInMonth(year, month)
  const firstDay = days[0].getDay()
  const cells: (Date | null)[] = Array(firstDay).fill(null).concat(days)
  while (cells.length % 7 !== 0) cells.push(null)
  const weeks: (Date | null)[][] = []
  for (let i = 0; i < cells.length; i += 7) weeks.push(cells.slice(i, i + 7))
  return weeks
}

const WEEKDAYS = ['日', '月', '火', '水', '木', '金', '土']
const WEEK_COLUMNS = 'repeat(7, minmax(0, 1fr))'

function weekdayColor(index: number) {
  if (index === 0) return UI.flag
  if (index === 6) return UI.mark
  return UI.ink
}

type ScheduleCalendarProps = {
  events: ScheduleEvent[]
  viewYear: number
  viewMonth: number
  /** 今日の判定に使う現在時刻。画面側で時刻の経過とタブ復帰に合わせて更新する */
  now: Date
  onMonthChange: (year: number, month: number) => void
  onCreate: (day: Date) => void
  onEdit: (event: ScheduleEvent) => void
}

export function ScheduleCalendar({ events, viewYear, viewMonth, now, onMonthChange, onCreate, onEdit }: ScheduleCalendarProps) {
  const eventsOnDay = (date: Date) => {
    return events.filter(ev => {
      const d = new Date(ev.scheduled_at)
      return d.getFullYear() === date.getFullYear() &&
        d.getMonth() === date.getMonth() &&
        d.getDate() === date.getDate()
    })
  }

  // 日付のボタンは、Tab で止まるのを1つ（focusDay の日）にし、ほかへは矢印キーなどで移る（SOCAIAGENT-837）。
  // 1か月で約30回 Tab を押さないと先へ進めなかったため。focusDay がその月に無ければ、今日（その月なら）か1日にする
  const [focusDay, setFocusDay] = useState<number | null>(null)
  const dayButtons = useRef(new Map<number, HTMLButtonElement>())
  // キーで移ったときだけ、描き直した後にその日のボタンへフォーカスを移す（月をまたぐと描き直しが要るため）
  const focusAfterRender = useRef(false)
  const daysInViewMonth = new Date(viewYear, viewMonth + 1, 0).getDate()
  const tabbableDay = focusDay !== null && focusDay <= daysInViewMonth
    ? focusDay
    : now.getFullYear() === viewYear && now.getMonth() === viewMonth ? now.getDate() : 1

  useEffect(() => {
    if (!focusAfterRender.current) return
    focusAfterRender.current = false
    dayButtons.current.get(tabbableDay)?.focus()
  })

  const handleDayKeyDown = (day: Date) => (e: KeyboardEvent<HTMLButtonElement>) => {
    const target = calendarKeyTarget(day, e.key)
    if (!target) return
    e.preventDefault()
    // 同じ日（日曜の Home・土曜の End）なら何もしない。状態が変わらず描き直されないので、
    // フォーカスの印だけが残り、後の別の描き直しでフォーカスを奪ってしまうため
    if (target.getTime() === day.getTime()) return
    onMonthChange(target.getFullYear(), target.getMonth())
    setFocusDay(target.getDate())
    focusAfterRender.current = true
  }

  const handlePrevMonth = () => {
    if (viewMonth === 0) onMonthChange(viewYear - 1, 11)
    else onMonthChange(viewYear, viewMonth - 1)
  }

  const handleNextMonth = () => {
    if (viewMonth === 11) onMonthChange(viewYear + 1, 0)
    else onMonthChange(viewYear, viewMonth + 1)
  }

  const weeks = getCalendarGrid(viewYear, viewMonth)

  return (
    <Box component="section" aria-label="月間カレンダー" sx={{ minWidth: 0 }}>
      <Stack direction="row" alignItems="center" justifyContent="space-between" gap={1} sx={{ mb: 2 }}>
        <Typography variant="h5" component="h2" sx={{ fontVariantNumeric: 'tabular-nums' }}>
          {viewYear}年{viewMonth + 1}月
        </Typography>
        <Stack direction="row" alignItems="center" role="group" aria-label="表示する月を切り替える" sx={{
          bgcolor: UI.tint, borderRadius: 1,
          '& .MuiIconButton-root': {
            color: UI.inkSoft,
            '&:hover': { bgcolor: UI.markTint, color: UI.mark },
          },
        }}>
          <Tooltip title="前の月">
            <IconButton onClick={handlePrevMonth} aria-label="前の月">
              <ChevronLeftIcon fontSize="small" />
            </IconButton>
          </Tooltip>
          <Box component="span" aria-hidden sx={{ width: '1px', height: 16, bgcolor: UI.rule }} />
          <Tooltip title="次の月">
            <IconButton onClick={handleNextMonth} aria-label="次の月">
              <ChevronRightIcon fontSize="small" />
            </IconButton>
          </Tooltip>
        </Stack>
      </Stack>

      {/* 曜日と週の列幅をそろえ、企業名が長くても日付の位置を動かさない。 */}
      <Box sx={{ border: 1, borderColor: UI.rule, bgcolor: UI.field }}>
        <Box sx={{ display: 'grid', gridTemplateColumns: WEEK_COLUMNS, bgcolor: UI.tint }}>
          {WEEKDAYS.map((d, i) => (
            <Typography key={d} component="span" variant="caption" sx={{
              py: 0.75, textAlign: 'center', color: weekdayColor(i), fontWeight: 700,
            }}>
              {d}
            </Typography>
          ))}
        </Box>

        {weeks.map((week, wi) => (
          <Box key={wi} sx={{ display: 'grid', gridTemplateColumns: WEEK_COLUMNS, borderTop: 1, borderColor: UI.ruleSoft }}>
            {week.map((day, di) => {
              const isToday = day &&
                day.getFullYear() === now.getFullYear() &&
                day.getMonth() === now.getMonth() &&
                day.getDate() === now.getDate()
              const dayEvents = day ? eventsOnDay(day) : []
              const dayLabel = day ? `${day.getFullYear()}年${day.getMonth() + 1}月${day.getDate()}日` : ''
              return (
                <Box
                  key={di}
                  onClick={() => day && onCreate(day)}
                  sx={{
                    minHeight: { xs: 54, sm: 64, lg: 72 },
                    minWidth: 0,
                    borderInlineEnd: di < 6 ? `1px solid ${UI.ruleSoft}` : 'none',
                    bgcolor: !day ? UI.tint : isToday ? UI.markTint : UI.field,
                    cursor: day ? 'pointer' : 'default',
                    '&:hover': day ? { bgcolor: UI.markTint } : {},
                  }}
                >
                  {day && (
                    <>
                      {/* マス全体のクリックはマウス・タップ用に残し、キーボードの入口は日付のボタン1つにする（#2215）。
                          押すとマスのクリックへ伝わり、予定の追加を開く。
                          Tab で止まるのは月の中で1日だけで、ほかの日へは矢印キーなどで移る（SOCAIAGENT-837） */}
                      <Box
                        component="button"
                        type="button"
                        ref={(el: HTMLButtonElement | null) => {
                          if (el) dayButtons.current.set(day.getDate(), el)
                          else dayButtons.current.delete(day.getDate())
                        }}
                        tabIndex={day.getDate() === tabbableDay ? 0 : -1}
                        onKeyDown={handleDayKeyDown(day)}
                        onFocus={() => setFocusDay(day.getDate())}
                        aria-label={`${dayLabel}、予定を追加`}
                        aria-current={isToday ? 'date' : undefined}
                        sx={{
                          px: { xs: 0, sm: 0.5 }, border: 0, font: 'inherit', cursor: 'pointer',
                          width: '100%', minHeight: TOUCH_TARGET_MIN, display: 'flex', alignItems: 'center',
                          bgcolor: 'transparent', color: weekdayColor(di),
                          '&:focus-visible': { outlineOffset: -2 },
                        }}
                      >
                        <Box component="span" sx={{
                          width: 28, height: 28, borderRadius: '50%', display: 'grid', placeItems: 'center',
                          bgcolor: isToday ? 'primary.main' : 'transparent',
                          color: isToday ? 'primary.contrastText' : 'inherit',
                          fontWeight: isToday ? 700 : 400, fontVariantNumeric: 'tabular-nums',
                        }}>
                          {day.getDate()}
                        </Box>
                      </Box>
                      <Stack>
                        {dayEvents.map(ev => (
                          <Tooltip key={ev.id} title={`${ev.company_name} - ${ev.stage}${ev.title ? ` (${ev.title})` : ''}`}>
                            {/* 予定の帯はボタンにして、キーボードでも編集を開けるようにする。名前は企業名と種類（#2215） */}
                            <Box
                              component="button"
                              type="button"
                              aria-label={`${ev.company_name}、${ev.stage}${ev.title ? `（${ev.title}）` : ''}、予定を編集`}
                              onClick={e => { e.stopPropagation(); onEdit(ev) }}
                              sx={{
                                display: 'block', width: '100%', minHeight: TOUCH_TARGET_MIN, border: 0,
                                px: { xs: 0.125, sm: 0.5 }, py: 0.25, textAlign: 'left',
                                font: 'inherit', bgcolor: 'transparent', cursor: 'pointer', color: UI.ink,
                                '&:focus-visible': { outlineOffset: -2 },
                                '&:hover > span': { bgcolor: UI.markTint },
                              }}
                            >
                              {/* 種類は色の線だけでなく略称でも示す（#2218）。名前は Tooltip にも出す */}
                              <Box component="span" sx={{
                                display: 'block', px: { xs: 0.25, sm: 0.75 }, py: 0.25,
                                borderInlineStart: '3px solid', borderColor: stageColor(ev.stage), bgcolor: UI.tint,
                                '& > span': { display: 'block', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', lineHeight: 1.25 },
                              }}>
                                <Typography component="span" variant="caption" data-testid="schedule-stage-short" fontWeight={700}>
                                  {stageShort(ev.stage)}
                                </Typography>
                                <Typography component="span" variant="caption" color={UI.inkSoft}>
                                  {ev.company_name}
                                </Typography>
                              </Box>
                            </Box>
                          </Tooltip>
                        ))}
                      </Stack>
                    </>
                  )}
                </Box>
              )
            })}
          </Box>
        ))}
      </Box>
    </Box>
  )
}

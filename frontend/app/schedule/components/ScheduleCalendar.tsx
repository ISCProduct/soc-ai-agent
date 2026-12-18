import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { Box, Divider, IconButton, Paper, Stack, Tooltip, Typography } from '@mui/material'
import ArrowBackIosIcon from '@mui/icons-material/ArrowBackIos'
import ArrowForwardIosIcon from '@mui/icons-material/ArrowForwardIos'
import { SCHEDULE_STAGE_TEXT } from '@/lib/student-theme'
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

type ScheduleCalendarProps = {
  events: ScheduleEvent[]
  viewYear: number
  viewMonth: number
  onMonthChange: (year: number, month: number) => void
  onCreate: (day: Date) => void
  onEdit: (event: ScheduleEvent) => void
}

export function ScheduleCalendar({ events, viewYear, viewMonth, onMonthChange, onCreate, onEdit }: ScheduleCalendarProps) {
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
  const now = new Date()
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
  const today = new Date()

  return (
    <Paper elevation={1} sx={{ borderRadius: 2, overflow: 'hidden', mb: 3 }}>
      {/* Month navigation */}
      <Stack direction="row" alignItems="center" justifyContent="center" sx={{ p: 2, bgcolor: '#fff' }}>
        <IconButton onClick={handlePrevMonth} aria-label="前の月"><ArrowBackIosIcon fontSize="small" /></IconButton>
        <Typography variant="h6" fontWeight={600} sx={{ minWidth: { xs: 120, sm: 160 }, textAlign: 'center' }}>
          {viewYear}年 {viewMonth + 1}月
        </Typography>
        <IconButton onClick={handleNextMonth} aria-label="次の月"><ArrowForwardIosIcon fontSize="small" /></IconButton>
      </Stack>

      <Divider />

      {/* Weekday headers */}
      {/* 曜日行とカレンダー行は同じ列定義にする。
          1fr は最小コンテンツ幅を下回れないため、長い企業名が入った週だけ
          列幅が変わり、曜日と日付の対応がずれていた
          （320pxでは右端の25・26日が画面外へ消えた）。 */}
      <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(7, minmax(0, 1fr))', bgcolor: '#f9f9f9' }}>
        {WEEKDAYS.map((d, i) => (
          <Box key={d} sx={{
            p: { xs: 0.5, sm: 1 }, textAlign: 'center',
            color: i === 0 ? '#d32f2f' : i === 6 ? '#1565c0' : 'text.secondary',
            fontWeight: 600, fontSize: { xs: '0.65rem', sm: '0.85rem' },
          }}>
            {d}
          </Box>
        ))}
      </Box>

      <Divider />

      {/* Calendar grid */}
      <Box>
        {weeks.map((week, wi) => (
          <Box key={wi} sx={{ display: 'grid', gridTemplateColumns: 'repeat(7, minmax(0, 1fr))', borderBottom: wi < weeks.length - 1 ? '1px solid #eee' : 'none' }}>
            {week.map((day, di) => {
              const isToday = day &&
                day.getFullYear() === today.getFullYear() &&
                day.getMonth() === today.getMonth() &&
                day.getDate() === today.getDate()
              const dayEvents = day ? eventsOnDay(day) : []
              const dayLabel = day ? `${day.getFullYear()}年${day.getMonth() + 1}月${day.getDate()}日` : ''
              return (
                <Box
                  key={di}
                  onClick={() => day && onCreate(day)}
                  sx={{
                    minHeight: { xs: 52, sm: 80 },
                    // 列が中身に押し広げられないようにする。
                    // これが無いと minmax(0,1fr) でもセル自身が最小幅を主張する。
                    minWidth: 0,
                    overflow: 'hidden',
                    p: 0.5,
                    borderRight: di < 6 ? '1px solid #eee' : 'none',
                    bgcolor: day ? '#fff' : '#f9f9f9',
                    cursor: day ? 'pointer' : 'default',
                    '&:hover': day ? { bgcolor: '#f0f4ff' } : {},
                    transition: 'background-color 0.15s',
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
                          p: 0, border: 0, font: 'inherit', cursor: 'pointer',
                          width: { xs: 20, sm: 26 }, height: { xs: 20, sm: 26 }, borderRadius: '50%', display: 'flex',
                          alignItems: 'center', justifyContent: 'center',
                          bgcolor: isToday ? 'primary.main' : 'transparent',
                          color: isToday ? '#fff' : di === 0 ? '#d32f2f' : di === 6 ? '#1565c0' : 'text.primary',
                          fontSize: { xs: '0.65rem', sm: '0.85rem' }, fontWeight: isToday ? 700 : 400,
                          mb: 0.5,
                        }}
                      >
                        {day.getDate()}
                      </Box>
                      <Stack spacing={0.3}>
                        {dayEvents.map(ev => (
                          <Tooltip key={ev.id} title={`${ev.company_name} - ${ev.stage}${ev.title ? ` (${ev.title})` : ''}`}>
                            {/* 予定の帯はボタンにして、キーボードでも編集を開けるようにする。名前は企業名と種類（#2215） */}
                            <Box
                              component="button"
                              type="button"
                              aria-label={`${ev.company_name}、${ev.stage}${ev.title ? `（${ev.title}）` : ''}、予定を編集`}
                              onClick={e => { e.stopPropagation(); onEdit(ev) }}
                              sx={{
                                display: 'block', width: '100%', border: 0, font: 'inherit', textAlign: 'left',
                                bgcolor: stageColor(ev.stage),
                                color: SCHEDULE_STAGE_TEXT,
                                borderRadius: 0.5,
                                px: 0.5,
                                fontSize: { xs: '0.55rem', sm: '0.7rem' },
                                whiteSpace: 'nowrap',
                                overflow: 'hidden',
                                textOverflow: 'ellipsis',
                                cursor: 'pointer',
                              }}
                            >
                              {/* 種類は色だけでなく略称でも示す（#2218）。名前は Tooltip にも出す */}
                              <Box component="span" data-testid="schedule-stage-short" sx={{ fontWeight: 700, mr: 0.5 }}>
                                {stageShort(ev.stage)}
                              </Box>
                              {ev.company_name}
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
    </Paper>
  )
}

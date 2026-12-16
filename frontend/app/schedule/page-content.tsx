'use client'

import { useEffect, useRef, useState, useCallback, type KeyboardEvent } from 'react'
import { formatDateTime } from '@/lib/i18n/format'
import { useRouter } from 'next/navigation'
import {
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  IconButton,
  MenuItem,
  Stack,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { scheduleStageColor, UI } from '@/lib/design/tokens'
import { SCHEDULE_STAGES, SCHEDULE_STAGE_TEXT, TOUCH_TARGET_MIN, type ScheduleStage } from '@/lib/student-theme'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import ChevronLeftIcon from '@mui/icons-material/ChevronLeft'
import ChevronRightIcon from '@mui/icons-material/ChevronRight'
import AddIcon from '@mui/icons-material/Add'
import EditIcon from '@mui/icons-material/Edit'
import DeleteIcon from '@mui/icons-material/Delete'
import FileDownloadIcon from '@mui/icons-material/FileDownload'
import { authService } from '@/lib/auth'
import { datetimeLocalToISO, formatLocalDateKey, isoToDatetimeLocal } from '@/lib/datetime-local'
import { calendarKeyTarget } from '@/lib/schedule-calendar-keys'
import { BottomNavSpacer } from '@/components/common/BottomNavSpacer'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { scheduleContentSx, scheduleFrameSx, scheduleMonthLayoutSx, scheduleUpcomingSx } from './layout-styles'

// カレンダーの帯に出す略称。種類を色だけでなく文字でも示す（#2218）
// 段階の一覧は lib/student-theme.ts の SCHEDULE_STAGES が正。段階を足したときに略称の漏れを型で見つけられるよう Record にする。
// 色は同じファイルの SCHEDULE_STAGE_COLORS（白文字で 4.5:1 以上・高コントラストに追従。#2219）
const STAGE_SHORT: Record<ScheduleStage, string> = {
  書類選考: '書類',
  '1次面接': '1次',
  '2次面接': '2次',
  最終面接: '最終',
  内定: '内定',
  その他: '他',
}

const STAGE_OPTIONS = SCHEDULE_STAGES.map((stage) => ({ value: stage, label: stage, short: STAGE_SHORT[stage] }))

type ScheduleEvent = {
  id: number
  user_id: number
  company_name: string
  stage: string
  title: string
  scheduled_at: string
  notes: string
  created_at: string
  updated_at: string
}

type EventFormState = {
  company_name: string
  stage: string
  title: string
  scheduled_at: string
  notes: string
}

const EMPTY_FORM: EventFormState = {
  company_name: '',
  stage: '書類選考',
  title: '',
  scheduled_at: '',
  notes: '',
}

/** 段階の塗りの色。知らない種類は「その他」の色にする */
function stageColor(stage: string): string {
  return scheduleStageColor(STAGE_OPTIONS.find(s => s.value === stage)?.value ?? 'その他')
}

/** カレンダーの帯に出す種類の略称。知らない種類はそのまま出す */
function stageShort(stage: string): string {
  return STAGE_OPTIONS.find(s => s.value === stage)?.short ?? stage
}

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
const UPCOMING_EVENT_LIMIT = 2
const CLOCK_REFRESH_INTERVAL_MS = 60_000
const WEEK_COLUMNS = 'repeat(7, minmax(0, 1fr))'

function weekdayColor(index: number) {
  if (index === 0) return UI.flag
  if (index === 6) return UI.mark
  return UI.ink
}

function StageLabel({ stage }: { stage: string }) {
  return (
    <Chip label={stage} size="small" sx={{
      bgcolor: stageColor(stage), color: SCHEDULE_STAGE_TEXT, height: 'auto', minHeight: 24,
      maxWidth: '100%', fontSize: '0.875rem',
      '& .MuiChip-label': { whiteSpace: 'normal', overflowWrap: 'anywhere', py: 0.25 },
    }} />
  )
}

export default function PageContent() {
  const router = useRouter()
  const [userId, setUserId] = useState<number | null>(null)
  const [events, setEvents] = useState<ScheduleEvent[]>([])
  const [error, setError] = useState<string | null>(null)
  // 追加・編集ダイアログの保存失敗。画面側の error に出すとダイアログの裏に隠れて見えない
  const [dialogError, setDialogError] = useState<string | null>(null)
  const [loadStatus, setLoadStatus] = useState<'loading' | 'ready' | 'error'>('loading')
  const [now, setNow] = useState(() => new Date())
  const [viewYear, setViewYear] = useState(new Date().getFullYear())
  const [viewMonth, setViewMonth] = useState(new Date().getMonth())
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editingId, setEditingId] = useState<number | null>(null)
  const [form, setForm] = useState<EventFormState>(EMPTY_FORM)
  const [saving, setSaving] = useState(false)
  // 削除の確認ダイアログで確認中のイベントID。null なら閉じている
  const [deleteTargetId, setDeleteTargetId] = useState<number | null>(null)

  useEffect(() => {
    const auth = authService.getStoredUser()
    if (!auth?.user_id) {
      router.push('/login')
      return
    }
    setUserId(auth.user_id)
  }, [router])

  const fetchEvents = useCallback(async () => {
    if (!userId) return
    try {
      const res = await fetch('/api/schedule')
      if (!res.ok) throw new Error('スケジュールを取得できませんでした。ページを再読み込みしてください。')
      const data = await res.json()
      setNow(new Date())
      setEvents(Array.isArray(data) ? data : [])
      setError(null)
      setLoadStatus('ready')
    } catch {
      setError('スケジュールを取得できませんでした。ページを再読み込みしてください。')
      setLoadStatus('error')
    }
  }, [userId])

  useEffect(() => {
    fetchEvents()
  }, [fetchEvents])

  useEffect(() => {
    // 非表示タブではタイマーの実行が遅れるため、表示に戻った時点で再判定する。
    const refreshOnVisible = () => {
      if (document.visibilityState === 'visible') setNow(new Date())
    }
    document.addEventListener('visibilitychange', refreshOnVisible)
    return () => document.removeEventListener('visibilitychange', refreshOnVisible)
  }, [])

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
    setViewYear(target.getFullYear())
    setViewMonth(target.getMonth())
    setFocusDay(target.getDate())
    focusAfterRender.current = true
  }

  const handlePrevMonth = () => {
    if (viewMonth === 0) { setViewMonth(11); setViewYear(y => y - 1) }
    else setViewMonth(m => m - 1)
  }

  const handleNextMonth = () => {
    if (viewMonth === 11) { setViewMonth(0); setViewYear(y => y + 1) }
    else setViewMonth(m => m + 1)
  }

  const openCreateDialog = (date?: Date) => {
    setEditingId(null)
    setForm({
      ...EMPTY_FORM,
      scheduled_at: date ? `${formatLocalDateKey(date)}T10:00` : '',
    })
    setDialogError(null)
    setDialogOpen(true)
  }

  const openEditDialog = (ev: ScheduleEvent) => {
    setEditingId(ev.id)
    setForm({
      company_name: ev.company_name,
      stage: ev.stage,
      title: ev.title,
      scheduled_at: isoToDatetimeLocal(ev.scheduled_at),
      notes: ev.notes,
    })
    setDialogError(null)
    setDialogOpen(true)
  }

  const handleSave = async () => {
    if (!userId) return
    setSaving(true)
    setDialogError(null)
    try {
      const payload = {
        ...form,
        scheduled_at: datetimeLocalToISO(form.scheduled_at),
      }
      const url = editingId
        ? `/api/schedule/${editingId}`
        : `/api/schedule`
      const method = editingId ? 'PUT' : 'POST'
      const res = await fetch(url, {
        method,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      })
      if (!res.ok) {
        // 応答本文はサーバー内部の文言を含みうるので出さない
        setDialogError('保存できませんでした。入力内容を確かめて、もう一度お試しください')
        return
      }
      setDialogOpen(false)
      await fetchEvents()
    } catch {
      setDialogError('保存できませんでした。通信を確かめてもう一度お試しください')
    } finally {
      setSaving(false)
    }
  }

  // 削除は確認ダイアログで確定するまで実行しない
  const requestDelete = (id: number) => {
    if (!userId) return
    setDeleteTargetId(id)
  }

  const handleDelete = async (id: number) => {
    if (!userId) return
    // 編集ダイアログから削除した場合も閉じる。失敗時のエラーは画面側に出すため
    setDialogOpen(false)
    try {
      const res = await fetch(`/api/schedule/${id}`, { method: 'DELETE' })
      if (!res.ok && res.status !== 204) throw new Error('削除に失敗しました')
      await fetchEvents()
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setDeleteTargetId(null)
    }
  }

  const handleExport = () => {
    if (!userId) return
    window.location.href = `/api/schedule/export`
  }

  const weeks = getCalendarGrid(viewYear, viewMonth)
  const nowTime = now.getTime()
  const todayKey = formatLocalDateKey(now)
  const tomorrowKey = formatLocalDateKey(new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1))
  const upcomingEvents = events
    .map(event => ({ event, startsAt: Date.parse(event.scheduled_at) }))
    .filter(({ startsAt }) => startsAt >= nowTime)
    .sort((a, b) => a.startsAt - b.startsAt)
    .slice(0, UPCOMING_EVENT_LIMIT)
  const nextStartsAt = upcomingEvents[0]?.startsAt

  useEffect(() => {
    // 開始時刻ちょうどは表示対象なので、その直後か定期更新の早い方で再判定する。
    const refreshAt = Math.min(
      now.getTime() + CLOCK_REFRESH_INTERVAL_MS,
      nextStartsAt === undefined ? Infinity : nextStartsAt + 1,
    )
    const timer = window.setTimeout(() => setNow(new Date()), Math.max(0, refreshAt - Date.now()))
    return () => window.clearTimeout(timer)
  }, [now, nextStartsAt])

  const monthEvents = events.filter(ev => {
    const d = new Date(ev.scheduled_at)
    return d.getFullYear() === viewYear && d.getMonth() === viewMonth
  }).sort((a, b) => Date.parse(a.scheduled_at) - Date.parse(b.scheduled_at))

  return (
    <Box sx={scheduleFrameSx}>
      <Box sx={scheduleContentSx}>
        <Box component="header" sx={{
          display: 'grid', alignItems: 'center', gap: { xs: 0.5, sm: 1 },
          gridTemplateColumns: 'minmax(0, 1fr) auto auto',
          gridTemplateAreas: { xs: '"back export export" "title title add"', sm: '"back back back" "title export add"' },
          mb: 3, pb: 2, borderBottom: 1, borderColor: UI.rule,
        }}>
          <Button color="inherit" startIcon={<ArrowBackIcon />} onClick={() => router.back()} aria-label="前のページに戻る"
            sx={{ gridArea: 'back', justifySelf: 'start', minHeight: TOUCH_TARGET_MIN }}>
            戻る
          </Button>
          <Typography variant="h4" component="h1" sx={{ gridArea: 'title', fontSize: { xs: '1.25rem', sm: '1.75rem' } }}>
            選考スケジュール
          </Typography>
          {/* スマホの1段目は右上の通知ベルの幅を空ける。 */}
          <Button startIcon={<FileDownloadIcon />} onClick={handleExport}
            sx={{ gridArea: 'export', justifySelf: 'end', minHeight: TOUCH_TARGET_MIN, mr: { xs: 6, sm: 0 } }}>
            予定を書き出す
          </Button>
          <Button variant="contained" disableElevation startIcon={<AddIcon />} onClick={() => openCreateDialog()}
            sx={{ gridArea: 'add', justifySelf: 'end', minHeight: TOUCH_TARGET_MIN }}>
            予定を追加
          </Button>
        </Box>

        {error && (
          <Alert severity="error" onClose={() => setError(null)} sx={{ mb: 2 }}>
            {error}
          </Alert>
        )}

        {loadStatus !== 'error' && (
          <Box component="section" aria-labelledby="schedule-upcoming-heading" sx={scheduleUpcomingSx}>
            <Typography
              id="schedule-upcoming-heading"
              component="h2"
              variant="h6"
              sx={{ mb: { xs: 1, sm: 1.5 } }}
            >
              次の予定
            </Typography>
            {loadStatus === 'loading' ? (
              <ListSkeleton rows={1} label="予定を読み込み中" />
            ) : upcomingEvents.length === 0 ? (
              <Box>
                <Typography>今後の予定はありません</Typography>
                <Typography variant="caption" color={UI.inkSoft}>
                  面接や締切を登録すると、日付が近い順にここに表示されます。
                </Typography>
              </Box>
            ) : (
              <Box component="ol" role="list" sx={{
                m: 0, p: 0, listStyle: 'none', display: 'grid', alignItems: 'stretch',
                gridTemplateColumns: { xs: 'minmax(0, 1fr)', md: upcomingEvents.length > 1 ? 'minmax(0, 1.2fr) minmax(0, 1fr)' : 'minmax(0, 1fr)' },
                gap: { xs: 1.5, md: 2.5 },
                '& > li + li': {
                  borderBlockStart: { xs: `1px solid ${UI.rule}`, md: 0 },
                  borderInlineStart: { xs: 0, md: `1px solid ${UI.rule}` },
                  pt: { xs: 1.5, md: 0 },
                  pl: { md: 2.5 },
                },
              }}>
                {upcomingEvents.map(({ event, startsAt }, index) => {
                  const date = new Date(startsAt)
                  const dateKey = formatLocalDateKey(date)
                  const dayLabel = dateKey === todayKey ? '今日' : dateKey === tomorrowKey ? '明日' : null
                  const title = event.title?.trim() || event.stage
                  const isNext = index === 0

                  return (
                    <Box key={event.id} component="li" sx={{
                      display: 'grid', gridTemplateColumns: { xs: '6rem minmax(0, 1fr)', sm: '7.25rem minmax(0, 1fr)' },
                      alignItems: 'center', columnGap: { xs: 1, sm: 1.5 },
                    }}>
                      <Box component="time" dateTime={event.scheduled_at} sx={{
                        display: 'grid', gap: 0.25,
                      }}>
                        <Typography component="span" variant="caption" color={UI.inkSoft} sx={{
                          display: 'flex', flexWrap: 'wrap', gap: 0.5, lineHeight: 1.25,
                        }}>
                          {dayLabel && <Box component="span" sx={{ color: UI.mark, fontWeight: 700 }}>{dayLabel}</Box>}
                          <span>{formatDateTime(date, {
                            year: date.getFullYear() !== now.getFullYear() ? 'numeric' : undefined,
                            month: 'numeric', day: 'numeric', weekday: 'short',
                          })}</span>
                        </Typography>
                        <Typography component="span" variant={isNext ? 'h4' : 'h5'} color={isNext ? UI.mark : UI.ink}
                          sx={{ lineHeight: 1.2, fontVariantNumeric: 'tabular-nums' }}>
                          {formatDateTime(date, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })}
                        </Typography>
                      </Box>
                      <Box>
                        <Typography variant="h6" component="p" sx={{ lineHeight: 1.4, overflowWrap: 'anywhere' }}>{title}</Typography>
                        <Stack direction="row" alignItems="center" gap={0.75} flexWrap="wrap" sx={{ mt: 0.5 }}>
                          <Typography variant="body1" color={UI.inkSoft} sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>{event.company_name}</Typography>
                          {title !== event.stage && <StageLabel stage={event.stage} />}
                        </Stack>
                      </Box>
                    </Box>
                  )
                })}
              </Box>
            )}
          </Box>
        )}

        <Box sx={scheduleMonthLayoutSx}>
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
                        onClick={() => day && openCreateDialog(day)}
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
                                    onClick={e => { e.stopPropagation(); openEditDialog(ev) }}
                                    sx={{
                                      display: 'block', width: '100%', minHeight: TOUCH_TARGET_MIN, border: 0,
                                        px: { xs: 0.125, sm: 0.5 }, py: 0.25, textAlign: 'left',
                                      font: 'inherit', bgcolor: 'transparent', cursor: 'pointer', color: UI.ink,
                                      '&:focus-visible': { outlineOffset: -2 },
                                      '&:hover > span': { bgcolor: UI.markTint },
                                    }}
                                  >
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

          <Box component="section" aria-labelledby="schedule-month-events-heading" sx={{ minWidth: 0 }}>
            <Stack justifyContent="center" sx={{ minHeight: TOUCH_TARGET_MIN, mb: { xs: 1, md: 2 } }}>
              <Typography id="schedule-month-events-heading" variant="h6" component="h2">
                {viewMonth + 1}月の予定
              </Typography>
            </Stack>
            {loadStatus === 'loading' ? (
              <ListSkeleton rows={2} announce={false} />
            ) : monthEvents.length > 0 ? (
              <Box component="ol" role="list" sx={{ listStyle: 'none', m: 0, p: 0, borderTop: 1, borderColor: UI.rule }}>
                {monthEvents.map(ev => (
                  <Box key={ev.id} component="li" sx={{ pb: 1.5, borderBottom: 1, borderColor: UI.rule }}>
                    <Stack direction="row" alignItems="center" justifyContent="space-between" gap={0.5}>
                      <Typography component="time" dateTime={ev.scheduled_at} variant="caption"
                        sx={{ color: UI.inkSoft, fontWeight: 700, fontVariantNumeric: 'tabular-nums' }}>
                        {formatDateTime(ev.scheduled_at, { month: 'long', day: 'numeric', hour: '2-digit', minute: '2-digit' })}
                      </Typography>
                      <Stack direction="row" sx={{ flexShrink: 0 }}>
                        <Tooltip title="予定を編集">
                          <IconButton size="small" onClick={() => openEditDialog(ev)} aria-label="予定を編集">
                            <EditIcon fontSize="small" />
                          </IconButton>
                        </Tooltip>
                        <Tooltip title="予定を削除">
                          <IconButton size="small" onClick={() => requestDelete(ev.id)} aria-label="予定を削除">
                            <DeleteIcon fontSize="small" />
                          </IconButton>
                        </Tooltip>
                      </Stack>
                    </Stack>
                    <Stack direction="row" alignItems="center" gap={0.75} mb={0.5} flexWrap="wrap">
                      <Typography fontWeight={700} sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>
                        {ev.company_name}
                      </Typography>
                      <StageLabel stage={ev.stage} />
                    </Stack>
                    {ev.title && (
                      <Typography sx={{ overflowWrap: 'anywhere' }}>{ev.title}</Typography>
                    )}
                    {ev.notes && (
                      <Typography color={UI.inkSoft} sx={{ mt: 0.5, overflowWrap: 'anywhere' }}>{ev.notes}</Typography>
                    )}
                  </Box>
                ))}
              </Box>
            ) : loadStatus === 'ready' && !error && (
              <Box sx={{ borderTop: 1, borderColor: UI.rule }}>
                <EmptyState
                  dense
                  title="この月の予定はまだありません"
                  description="面接や締切を登録すると、日付ごとに確認できます。"
                  action={<Button variant="outlined" onClick={() => openCreateDialog()} sx={{ minHeight: TOUCH_TARGET_MIN }}>予定を追加</Button>}
                />
              </Box>
            )}
          </Box>
        </Box>
      </Box>

      {/* Create / Edit dialog */}
      {/* 保存中は閉じない（閉じると保存の失敗がダイアログの中に出ても見えない） */}
      <Dialog open={dialogOpen} onClose={() => { if (!saving) setDialogOpen(false) }} maxWidth="sm" fullWidth aria-labelledby="schedule-event-form-title">
        <DialogTitle id="schedule-event-form-title">{editingId ? 'イベントを編集' : 'イベントを追加'}</DialogTitle>
        <DialogContent>
          {dialogError && (
            <Alert severity="error" sx={{ mt: 1 }}>
              {dialogError}
            </Alert>
          )}
          <Stack spacing={2} mt={1}>
            <TextField
              label="企業名"
              required
              value={form.company_name}
              onChange={e => setForm(f => ({ ...f, company_name: e.target.value }))}
              fullWidth
            />
            <TextField
              select
              label="選考ステージ"
              value={form.stage}
              onChange={e => setForm(f => ({ ...f, stage: e.target.value }))}
              fullWidth
            >
              {STAGE_OPTIONS.map(opt => (
                <MenuItem key={opt.value} value={opt.value}>{opt.label}</MenuItem>
              ))}
            </TextField>
            <TextField
              label="タイトル（任意）"
              value={form.title}
              onChange={e => setForm(f => ({ ...f, title: e.target.value }))}
              fullWidth
            />
            <TextField
              label="日時"
              type="datetime-local"
              required
              value={form.scheduled_at}
              onChange={e => setForm(f => ({ ...f, scheduled_at: e.target.value }))}
              fullWidth
              InputLabelProps={{ shrink: true }}
            />
            <TextField
              label="メモ"
              value={form.notes}
              onChange={e => setForm(f => ({ ...f, notes: e.target.value }))}
              fullWidth
              multiline
              rows={3}
            />
          </Stack>
        </DialogContent>
        <DialogActions>
          {editingId && (
            <Button
              color="error"
              onClick={() => requestDelete(editingId)}
            >
              削除
            </Button>
          )}
          <Box flex={1} />
          <Button onClick={() => setDialogOpen(false)} disabled={saving}>キャンセル</Button>
          <Button variant="contained" onClick={handleSave} disabled={saving || !form.company_name.trim() || !form.scheduled_at}>
            {saving ? '保存中...' : '保存'}
          </Button>
        </DialogActions>
      </Dialog>
      <ConfirmDialog
        open={deleteTargetId !== null}
        title="イベントを削除"
        message="このイベントを削除しますか？"
        confirmLabel="削除する"
        destructive
        onConfirm={async () => {
          if (deleteTargetId !== null) await handleDelete(deleteTargetId)
        }}
        onCancel={() => setDeleteTargetId(null)}
      />
      <BottomNavSpacer />
    </Box>
  )
}

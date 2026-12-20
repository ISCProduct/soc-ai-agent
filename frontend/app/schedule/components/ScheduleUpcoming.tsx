import { Box, Stack, Typography } from '@mui/material'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { UI } from '@/lib/design/tokens'
import { formatLocalDateKey } from '@/lib/datetime-local'
import { formatDateTime } from '@/lib/i18n/format'
import { scheduleUpcomingSx } from '../layout-styles'
import type { ScheduleEvent } from '../types'
import { StageLabel } from './StageLabel'

export type UpcomingEvent = { event: ScheduleEvent; startsAt: number }

const UPCOMING_EVENT_LIMIT = 2

/** 現在時刻以降の予定を、近い順に最大2件返す。表示している月には依らない */
export function upcomingEventsOf(events: ScheduleEvent[], now: Date): UpcomingEvent[] {
  const nowTime = now.getTime()
  return events
    .map(event => ({ event, startsAt: Date.parse(event.scheduled_at) }))
    .filter(({ startsAt }) => startsAt >= nowTime)
    .sort((a, b) => a.startsAt - b.startsAt)
    .slice(0, UPCOMING_EVENT_LIMIT)
}

type ScheduleUpcomingProps = {
  upcomingEvents: UpcomingEvent[]
  now: Date
  loading: boolean
}

export function ScheduleUpcoming({ upcomingEvents, now, loading }: ScheduleUpcomingProps) {
  const todayKey = formatLocalDateKey(now)
  const tomorrowKey = formatLocalDateKey(new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1))

  return (
    <Box component="section" aria-labelledby="schedule-upcoming-heading" sx={scheduleUpcomingSx}>
      <Typography
        id="schedule-upcoming-heading"
        component="h2"
        variant="h6"
        sx={{ mb: { xs: 1, sm: 1.5 } }}
      >
        次の予定
      </Typography>
      {loading ? (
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
  )
}

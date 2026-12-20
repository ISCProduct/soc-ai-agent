import { Box, Button, IconButton, Stack, Tooltip, Typography } from '@mui/material'
import EditIcon from '@mui/icons-material/Edit'
import DeleteIcon from '@mui/icons-material/Delete'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { UI } from '@/lib/design/tokens'
import { formatDateTime } from '@/lib/i18n/format'
import { TOUCH_TARGET_MIN } from '@/lib/student-theme'
import type { ScheduleEvent } from '../types'
import { StageLabel } from './StageLabel'

type ScheduleEventListProps = {
  events: ScheduleEvent[]
  viewYear: number
  viewMonth: number
  loaded: boolean
  hasError: boolean
  onCreate: () => void
  onEdit: (event: ScheduleEvent) => void
  onDelete: (id: number) => void
}

export function ScheduleEventList({
  events, viewYear, viewMonth, loaded, hasError, onCreate, onEdit, onDelete,
}: ScheduleEventListProps) {
  const monthEvents = events
    .filter(event => {
      const date = new Date(event.scheduled_at)
      return date.getFullYear() === viewYear && date.getMonth() === viewMonth
    })
    .sort((a, b) => Date.parse(a.scheduled_at) - Date.parse(b.scheduled_at))

  return (
    <Box component="section" aria-labelledby="schedule-month-events-heading" sx={{ minWidth: 0 }}>
      <Stack justifyContent="center" sx={{ minHeight: TOUCH_TARGET_MIN, mb: { xs: 1, md: 2 } }}>
        <Typography id="schedule-month-events-heading" variant="h6" component="h2">
          {viewMonth + 1}月の予定
        </Typography>
      </Stack>
      {!loaded ? (
        // 読み込み中の読み上げは「次の予定」の側で行う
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
                    <IconButton size="small" onClick={() => onEdit(ev)} aria-label="予定を編集">
                      <EditIcon fontSize="small" />
                    </IconButton>
                  </Tooltip>
                  <Tooltip title="予定を削除">
                    <IconButton size="small" onClick={() => onDelete(ev.id)} aria-label="予定を削除">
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
      ) : !hasError && (
        <Box sx={{ borderTop: 1, borderColor: UI.rule }}>
          <EmptyState
            dense
            title="この月の予定はまだありません"
            description="面接や締切を登録すると、日付ごとに確認できます。"
            action={<Button variant="outlined" onClick={() => onCreate()} sx={{ minHeight: TOUCH_TARGET_MIN }}>予定を追加</Button>}
          />
        </Box>
      )}
    </Box>
  )
}

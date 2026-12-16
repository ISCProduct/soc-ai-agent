import { Box, Button, Chip, IconButton, Paper, Stack, Typography } from '@mui/material'
import EditIcon from '@mui/icons-material/Edit'
import DeleteIcon from '@mui/icons-material/Delete'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { formatDateTime } from '@/lib/i18n/format'
import { SCHEDULE_STAGE_TEXT } from '@/lib/student-theme'
import { stageColor } from '../schedule-stage'
import type { ScheduleEvent } from '../types'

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
    .sort((a, b) => new Date(a.scheduled_at).getTime() - new Date(b.scheduled_at).getTime())

  return (
    <>
      <Typography variant="h6" fontWeight={600} mb={2}>
        {viewYear}年 {viewMonth + 1}月 のイベント一覧
      </Typography>
      {monthEvents.map(ev => (
        <Paper key={ev.id} elevation={1} sx={{ p: 2, mb: 1.5, borderRadius: 2, borderLeft: `4px solid ${stageColor(ev.stage)}` }}>
          <Stack direction="row" alignItems="flex-start" spacing={2}>
            {/*
              390px では企業名・段階・面接名を1行に詰めると面接名が数文字ずつに
              割れて読めなくなる（UI監査 R5）。1行目は企業名と段階だけにし、
              日時・面接名・メモはそれぞれ独立した行に落とす。
              minWidth:0 がないと長い企業名が右の編集/削除ボタンを押し出す。
            */}
            <Box flex={1} minWidth={0}>
              <Stack direction="row" alignItems="center" spacing={1} mb={0.5} flexWrap="wrap" useFlexGap>
                <Typography fontWeight={600} sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>{ev.company_name}</Typography>
                <Chip label={ev.stage} size="small" sx={{ bgcolor: stageColor(ev.stage), color: SCHEDULE_STAGE_TEXT, height: 20, fontSize: '0.7rem', flexShrink: 0 }} />
              </Stack>
              <Typography variant="body2" color="text.secondary">
                {formatDateTime(ev.scheduled_at, { month: 'long', day: 'numeric', hour: '2-digit', minute: '2-digit' })}
              </Typography>
              {ev.title && (
                <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>
                  {ev.title}
                </Typography>
              )}
              {ev.notes && (
                <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5, overflowWrap: 'anywhere' }}>
                  {ev.notes}
                </Typography>
              )}
            </Box>
            <Stack direction="row" sx={{ flexShrink: 0 }}>
              <IconButton size="small" onClick={() => onEdit(ev)} aria-label="予定を編集">
                <EditIcon fontSize="small" />
              </IconButton>
              <IconButton size="small" onClick={() => onDelete(ev.id)} aria-label="予定を削除">
                <DeleteIcon fontSize="small" />
              </IconButton>
            </Stack>
          </Stack>
        </Paper>
      ))}

      {!loaded ? (
        <ListSkeleton rows={2} label="予定を読み込み中" />
      ) : !hasError && monthEvents.length === 0 && (
        <EmptyState
          title="この月の予定はまだありません"
          description="面接や締切を登録すると、日付ごとに確認できます。"
          action={<Button variant="outlined" onClick={() => onCreate()}>予定を追加</Button>}
        />
      )}
    </>
  )
}

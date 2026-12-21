'use client'

import { useEffect, useState } from 'react'
import { useRouter } from 'next/navigation'
import Link from 'next/link'
import { Box, Button, Stack, Typography } from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import FileDownloadIcon from '@mui/icons-material/FileDownload'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { StudentHeaderActions } from '@/components/layout/GlobalNavMenu'
import { ErrorState } from '@/components/common/ErrorState'
import { BottomNavSpacer } from '@/components/common/BottomNavSpacer'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { authService } from '@/lib/auth'
import { UI } from '@/lib/design/tokens'
import { TOUCH_TARGET_MIN } from '@/lib/student-theme'
import { ScheduleCalendar } from './components/ScheduleCalendar'
import { ScheduleEditDialog } from './components/ScheduleEditDialog'
import { ScheduleEventList } from './components/ScheduleEventList'
import { ScheduleUpcoming, upcomingEventsOf } from './components/ScheduleUpcoming'
import { useSchedules } from './hooks/useSchedules'
import { scheduleContentSx, scheduleFrameSx, scheduleMonthLayoutSx } from './layout-styles'

const CLOCK_REFRESH_INTERVAL_MS = 60_000

export default function PageContent() {
  const router = useRouter()
  const [userId, setUserId] = useState<number | null>(null)
  const [viewYear, setViewYear] = useState(new Date().getFullYear())
  const [viewMonth, setViewMonth] = useState(new Date().getMonth())
  const [now, setNow] = useState(() => new Date())

  useEffect(() => {
    const auth = authService.getStoredUser()
    if (!auth?.user_id) {
      router.push('/login')
      return
    }
    setUserId(auth.user_id)
  }, [router])

  const schedules = useSchedules(userId)

  // 予定を取り直したら、その時点の時刻で「次の予定」を判定し直す
  const [eventsSeen, setEventsSeen] = useState(schedules.events)
  if (eventsSeen !== schedules.events) {
    setEventsSeen(schedules.events)
    setNow(new Date())
  }

  useEffect(() => {
    // 非表示タブではタイマーの実行が遅れるため、表示に戻った時点で再判定する。
    const refreshOnVisible = () => {
      if (document.visibilityState === 'visible') setNow(new Date())
    }
    document.addEventListener('visibilitychange', refreshOnVisible)
    return () => document.removeEventListener('visibilitychange', refreshOnVisible)
  }, [])

  const upcomingEvents = upcomingEventsOf(schedules.events, now)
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

  const changeMonth = (year: number, month: number) => {
    setViewYear(year)
    setViewMonth(month)
  }

  const handleExport = () => {
    if (!userId) return
    window.location.href = '/api/schedule/export'
  }

  return (
    <Box sx={scheduleFrameSx}>
      <Box sx={scheduleContentSx}>
        {/* 通知ベルとメニューは1段目に置き、予定の操作と重ねない（SOCAIAGENT-851）。 */}
        <Box component="header" sx={{
          display: 'grid', alignItems: 'center', gap: { xs: 0.5, sm: 1 },
          gridTemplateColumns: 'minmax(0, 1fr) auto auto',
          gridTemplateAreas: { xs: '"back actions actions" "title title title" ". export add"', sm: '"back actions actions" "title export add"' },
          mb: 3, pb: 2, borderBottom: 1, borderColor: UI.rule,
        }}>
          <Button component={Link} href="/" color="inherit" startIcon={<ArrowBackIcon />}
            sx={{ gridArea: 'back', justifySelf: 'start', minHeight: TOUCH_TARGET_MIN }}>
            ホームへ戻る
          </Button>
          <Stack direction="row" spacing={1} alignItems="center" sx={{ gridArea: 'actions', justifySelf: 'end' }}>
            <StudentHeaderActions />
          </Stack>
          <Typography variant="h4" component="h1" sx={{ gridArea: 'title', fontSize: { xs: '1.25rem', sm: '1.75rem' } }}>
            選考スケジュール
          </Typography>
          <Button startIcon={<FileDownloadIcon />} onClick={handleExport}
            sx={{ gridArea: 'export', justifySelf: 'end', minHeight: TOUCH_TARGET_MIN }}>
            予定を書き出す
          </Button>
          <Button variant="contained" disableElevation startIcon={<AddIcon />} onClick={() => schedules.openCreateDialog()}
            sx={{ gridArea: 'add', justifySelf: 'end', minHeight: TOUCH_TARGET_MIN }}>
            予定を追加
          </Button>
        </Box>

        <ErrorAlert error={schedules.deleteError} onClose={schedules.clearDeleteError} />
        {schedules.loadError ? (
          <ErrorState title={schedules.loadError} onRetry={() => void schedules.reload()} />
        ) : (
          <ScheduleUpcoming upcomingEvents={upcomingEvents} now={now} loading={!schedules.loaded} />
        )}

        <Box sx={scheduleMonthLayoutSx}>
          <ScheduleCalendar
            events={schedules.events}
            viewYear={viewYear}
            viewMonth={viewMonth}
            now={now}
            onMonthChange={changeMonth}
            onCreate={schedules.openCreateDialog}
            onEdit={schedules.openEditDialog}
          />
          <ScheduleEventList
            events={schedules.events}
            viewYear={viewYear}
            viewMonth={viewMonth}
            loaded={schedules.loaded}
            hasError={Boolean(schedules.loadError)}
            onCreate={schedules.openCreateDialog}
            onEdit={schedules.openEditDialog}
            onDelete={schedules.requestDelete}
          />
        </Box>
      </Box>

      <ScheduleEditDialog
        open={schedules.dialogOpen}
        editingId={schedules.editingId}
        form={schedules.form}
        saving={schedules.saving}
        error={schedules.dialogError}
        onErrorClose={schedules.clearDialogError}
        onFormChange={schedules.setForm}
        onClose={schedules.closeDialog}
        onSave={schedules.saveSchedule}
        onDelete={schedules.requestDelete}
      />
      <ConfirmDialog
        open={schedules.deleteTargetId !== null}
        title="イベントを削除"
        message="このイベントを削除しますか？"
        confirmLabel="削除する"
        destructive
        onConfirm={schedules.confirmDelete}
        onCancel={schedules.cancelDelete}
      />
      <BottomNavSpacer />
    </Box>
  )
}

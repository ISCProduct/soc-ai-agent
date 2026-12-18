'use client'

import { useEffect, useState } from 'react'
import { useRouter } from 'next/navigation'
import { Box, Button, IconButton, Typography } from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import FileDownloadIcon from '@mui/icons-material/FileDownload'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { ErrorState } from '@/components/common/ErrorState'
import { BottomNavSpacer } from '@/components/common/BottomNavSpacer'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { authService } from '@/lib/auth'
import { ScheduleCalendar } from './components/ScheduleCalendar'
import { ScheduleEditDialog } from './components/ScheduleEditDialog'
import { ScheduleEventList } from './components/ScheduleEventList'
import { useSchedules } from './hooks/useSchedules'

export default function PageContent() {
  const router = useRouter()
  const [userId, setUserId] = useState<number | null>(null)
  const [viewYear, setViewYear] = useState(new Date().getFullYear())
  const [viewMonth, setViewMonth] = useState(new Date().getMonth())

  useEffect(() => {
    const auth = authService.getStoredUser()
    if (!auth?.user_id) {
      router.push('/login')
      return
    }
    setUserId(auth.user_id)
  }, [router])

  const schedules = useSchedules(userId)

  const changeMonth = (year: number, month: number) => {
    setViewYear(year)
    setViewMonth(month)
  }

  const handleExport = () => {
    if (!userId) return
    window.location.href = '/api/schedule/export'
  }

  return (
    <Box sx={{ minHeight: '100vh', bgcolor: 'background.default', p: { xs: 1.5, sm: 3 } }}>
      <Box sx={{ maxWidth: 900, mx: 'auto' }}>
        {/* Header */}
        <Box sx={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 1, mb: 3 }}>
          {/* size="small" のままだと34x34でモバイルのタップ領域が足りない（#1481） */}
          <IconButton onClick={() => router.back()} size="small" aria-label="前のページに戻る" sx={{ width: 44, height: 44 }}>
            <ArrowBackIcon />
          </IconButton>
          <Typography variant="h5" component="h1" fontWeight={700} sx={{ flex: 1, minWidth: 0, fontSize: { xs: '1.1rem', sm: '1.5rem' } }}>
            選考スケジュール
          </Typography>
          <Button
            variant="outlined"
            startIcon={<FileDownloadIcon />}
            onClick={handleExport}
            size="small"
          >
            .ics
          </Button>
          <Button
            variant="contained"
            startIcon={<AddIcon />}
            onClick={() => schedules.openCreateDialog()}
            size="small"
          >
            追加
          </Button>
        </Box>

        <ErrorAlert error={schedules.deleteError} onClose={schedules.clearDeleteError} />
        {schedules.loadError && (
          <ErrorState title={schedules.loadError} onRetry={() => void schedules.reload()} />
        )}

        <ScheduleCalendar
          events={schedules.events}
          viewYear={viewYear}
          viewMonth={viewMonth}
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

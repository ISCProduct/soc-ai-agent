import { Alert, Button, CircularProgress, LinearProgress, Paper, Stack, Typography } from '@mui/material'
import { JOB_STATUS_LABELS } from '../constants'
import type { Job } from '../types'
import { FailureBreakdown } from './FailureBreakdown'

type JobListProps = {
  job: Job
  processing: boolean
  rollbackMessage: string
  onContinue: () => void
  onPause: () => Promise<void>
  onResume: () => Promise<void>
  onCancel: () => void
  onRollback: () => void
}

export function JobList({ job, processing, rollbackMessage, onContinue, onPause, onResume, onCancel, onRollback }: JobListProps) {
  const progress = job.total_sessions > 0
    ? Math.min(100, Math.round(job.processed_sessions / job.total_sessions * 100))
    : 100

  return (
    <Paper variant="outlined" sx={{ p: 2 }}>
      <Stack direction={{ xs: 'column', sm: 'row' }} justifyContent="space-between" spacing={1}>
        <Typography variant="h6">ジョブ #{job.id} — {JOB_STATUS_LABELS[job.status]}</Typography>
        <Typography variant="body2" color="text.secondary">版 {job.calculation_version}</Typography>
      </Stack>
      <LinearProgress variant="determinate" value={progress} sx={{ my: 2 }} />
      <Typography>
        {job.processed_sessions} / {job.total_sessions} セッション処理済み
        {job.failed_sessions > 0 && `（失敗 ${job.failed_sessions} 件）`}
      </Typography>
      <FailureBreakdown failedSessions={job.failed_sessions} lastError={job.last_error} />
      <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>
        費用概算: ${job.estimated_cost_usd.toFixed(4)} USD
      </Typography>
      {rollbackMessage && (
        <Alert severity="info" sx={{ mt: 2 }}>{rollbackMessage}</Alert>
      )}
      <Stack direction="row" spacing={1} sx={{ mt: 2 }}>
        {job.status === 'running' && !processing && (
          <Button variant="contained" onClick={onContinue}>
            続行
          </Button>
        )}
        {job.status === 'running' && (
          <Button variant="outlined" onClick={() => void onPause()}>
            一時停止
          </Button>
        )}
        {job.status === 'paused' && (
          <Button variant="contained" disabled={processing} onClick={() => void onResume()}>
            再開
          </Button>
        )}
        {job.status === 'paused' && (
          <Button variant="outlined" color="error" disabled={processing} onClick={onCancel}>
            中止
          </Button>
        )}
        {(job.status === 'completed' || job.status === 'cancelled') && (
          <Button variant="outlined" color="error" disabled={processing} onClick={onRollback}>
            元に戻す
          </Button>
        )}
        {processing && <CircularProgress size={24} aria-label="再計算中" />}
      </Stack>
    </Paper>
  )
}

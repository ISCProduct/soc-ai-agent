import { Typography } from '@mui/material'
import { FAILURE_LABELS } from '../constants'

type FailureBreakdownProps = {
  failedSessions: number
  lastError?: string
}

export function FailureBreakdown({ failedSessions, lastError }: FailureBreakdownProps) {
  if (failedSessions <= 0 || !lastError) return null

  return (
    <Typography variant="body2" color="error" sx={{ mt: 1 }}>
      直近の失敗: {FAILURE_LABELS[lastError] ?? lastError}
    </Typography>
  )
}

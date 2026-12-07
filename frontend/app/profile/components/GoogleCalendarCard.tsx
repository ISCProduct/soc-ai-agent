'use client'

import { Box, Button, Card, CardContent, Chip, Typography } from '@mui/material'
import WorkIcon from '@mui/icons-material/Work'
import { Alert } from '@/components/common/Alert'
import type { GoogleCalendar } from '../useGoogleCalendar'

/** Google カレンダー連携のカード（連携の状態・連携・解除・状態の取得の再試行） */
export function GoogleCalendarCard({ calendar }: { calendar: GoogleCalendar }) {
  const { connected, disconnecting, message, statusError, statusLoading } = calendar

  return (
    <Card sx={{ borderRadius: 2 }}>
      <CardContent sx={{ p: 3 }}>
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 2 }}>
          <WorkIcon color="primary" />
          <Typography variant="h6" fontWeight="bold">
            Googleカレンダー連携
          </Typography>
          {connected && (
            <Chip label="連携済み" size="small" color="success" />
          )}
        </Box>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
          連携することで、面接スケジュールを登録・変更・キャンセルした際にGoogleカレンダーへ自動同期されます。
        </Typography>
        {message && (
          <Alert role="alert"
            severity={connected && message.includes('連携しました') ? 'success' : message.includes('解除') ? 'info' : 'error'}
            sx={{ mb: 2 }}
          >
            {message}
          </Alert>
        )}
        {statusError ? (
          <Alert role="alert"
            severity="warning"
            sx={{ mb: 2 }}
            action={
              <Button color="inherit" size="small" onClick={calendar.fetchStatus} disabled={statusLoading}>
                {statusLoading ? '再試行中...' : '再試行'}
              </Button>
            }
          >
            連携状態を確認できませんでした。通信状況をご確認のうえ、再試行してください。
          </Alert>
        ) : connected ? (
          <Button
            variant="outlined"
            color="error"
            size="small"
            onClick={calendar.disconnect}
            disabled={disconnecting}
          >
            {disconnecting ? '解除中...' : '連携を解除する'}
          </Button>
        ) : (
          <Button
            variant="contained"
            size="small"
            onClick={calendar.connect}
            sx={{ bgcolor: '#4285F4', '&:hover': { bgcolor: '#3367D6' } }}
          >
            Googleカレンダーと連携する
          </Button>
        )}
      </CardContent>
    </Card>
  )
}

import type { ReactNode } from 'react'
import { Box, Card, CardContent, Typography } from '@mui/material'

/** カードの見出しと、右側に置く操作（期間・軸の切り替え） */
export function SectionCard({
  title,
  subtitle,
  action,
  children,
  last = false,
}: {
  title: ReactNode
  subtitle?: ReactNode
  action?: ReactNode
  children: ReactNode
  last?: boolean
}) {
  return (
    <Card variant="outlined" sx={{ mb: last ? 0 : 3 }}>
      <CardContent>
        <Box
          sx={{
            display: 'flex',
            flexDirection: { xs: 'column', sm: 'row' },
            alignItems: { sm: 'center' },
            justifyContent: 'space-between',
            gap: 1,
            mb: 2,
          }}
        >
          <Box>
            <Typography variant="subtitle1" component="h2" fontWeight={700} sx={{ display: 'flex', alignItems: 'center', gap: 0.5 }}>
              {title}
            </Typography>
            {subtitle ? (
              <Typography variant="body2" color="text.secondary">
                {subtitle}
              </Typography>
            ) : null}
          </Box>
          {action}
        </Box>
        {children}
      </CardContent>
    </Card>
  )
}

/** 表ではない欄（内訳・グラフ）の0件のときの文。EmptyRow と同じ使い分け。 */
export function EmptyText({ pending, py = 3 }: { pending: boolean; py?: number }) {
  return (
    <Typography variant="body2" color="text.secondary" align="center" sx={{ py }}>
      {pending ? '読み込み中' : 'データなし'}
    </Typography>
  )
}

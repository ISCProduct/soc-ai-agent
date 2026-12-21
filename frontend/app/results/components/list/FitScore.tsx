'use client'

import { Box, Typography } from '@mui/material'
import { UI } from '@/lib/design/tokens'

/** 適合度。数字は大きく、「適合度」は小さく添える。 */
export function FitScore({ score }: { score: number }) {
  return (
    <Box sx={{ display: 'flex', alignItems: 'baseline', gap: 0.75, whiteSpace: 'nowrap' }}>
      <Typography variant="caption" component="span" sx={{ color: UI.inkSoft }}>適合度</Typography>
      <Typography variant="h5" component="span" sx={{ lineHeight: 1.25, fontWeight: 700, color: UI.ink, fontVariantNumeric: 'tabular-nums' }}>{score}</Typography>
    </Box>
  )
}

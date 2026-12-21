import { Box, Paper, Stack, Typography } from '@mui/material'
import type { SummaryColors } from './summaryColors'

interface Props {
  strengths: string[] | null
  improvements: string[] | null
  colors: SummaryColors
}

export default function SummaryHighlights({ strengths, improvements, colors }: Props) {
  const { paperBg, paperBorder, textSecondary } = colors
  if (!strengths?.length && !improvements?.length) return null

  // 次に取り組む改善点を、強みより先に読める順で表示する。
  return (
    <Box sx={{
      display: 'grid',
      gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr' },
      gap: 2,
      order: 2,
      '& > :nth-of-type(1)': { order: 2 },
      '& > :nth-of-type(2)': { order: 1 },
    }}>
      {strengths && strengths.length > 0 && (
        <Paper sx={{ bgcolor: paperBg, border: paperBorder, p: 3, borderRadius: 2 }}>
          <Typography sx={{ color: colors.strong, fontWeight: 700, mb: 1.5 }}>強み</Typography>
          <Stack spacing={1}>
            {strengths.map((s, i) => (
              <Box key={i} sx={{ display: 'flex', alignItems: 'flex-start', gap: 1 }}>
                <Typography sx={{ color: colors.strong, fontSize: 16, lineHeight: 1.4, flexShrink: 0 }}>✓</Typography>
                <Typography variant="body2" sx={{ color: textSecondary, lineHeight: 1.6 }}>{s}</Typography>
              </Box>
            ))}
          </Stack>
        </Paper>
      )}
      {improvements && improvements.length > 0 && (
        <Paper sx={{ bgcolor: paperBg, border: paperBorder, p: 3, borderRadius: 2 }}>
          <Typography sx={{ color: colors.improvement, fontWeight: 700, mb: 1.5 }}>改善点</Typography>
          <Stack spacing={1}>
            {improvements.map((item, i) => (
              <Box key={i} sx={{ display: 'flex', alignItems: 'flex-start', gap: 1 }}>
                {/*
                  「→」をやめた。矢印は「次に進む」を意味するが、
                  ここは改善点の列挙で順序も遷移も無い。
                */}
                <Typography sx={{ color: colors.improvement, fontSize: 16, lineHeight: 1.4, flexShrink: 0 }}>・</Typography>
                <Typography variant="body2" sx={{ color: textSecondary, lineHeight: 1.6 }}>{item}</Typography>
              </Box>
            ))}
          </Stack>
        </Paper>
      )}
    </Box>
  )
}

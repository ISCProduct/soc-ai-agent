import { Box, Chip, Paper, Typography } from '@mui/material'
import type { SummaryColors } from './summaryColors'

interface Props {
  summaryText: string
  scores: Record<string, number> | null
  colors: SummaryColors
}

export default function SummaryText({ summaryText, scores, colors }: Props) {
  const { paperBg, paperBorder, textSecondary, textMuted } = colors
  // 評価項目がないレポートでは 0/0 を避け、総合スコアを表示しない。
  const scoreValues = Object.values(scores ?? {})
  const overallScore = scoreValues.length > 0
    ? Math.round((scoreValues.reduce((sum, value) => sum + value, 0) / scoreValues.length) * 10) / 10
    : null

  return (
    <Paper sx={{ bgcolor: paperBg, border: paperBorder, p: 3, borderRadius: 2 }}>
      <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', mb: 1.5 }}>
        <Typography sx={{ color: colors.score, fontWeight: 700 }}>総合評価</Typography>
        {overallScore !== null && (
          <Chip
            label={`${overallScore} / 5`}
            size="small"
            sx={{ bgcolor: colors.scoreBadge, color: colors.onScoreBadge, fontWeight: 700, fontSize: 13 }}
          />
        )}
      </Box>
      {/*
        SOCAIAGENT-1011: 総合スコアは AI の評価なので、確定した評価ではないことを同じ枠の中で添える（UI ルール 6 章）。
        語調は質問の種類ごとの評価（QuestionCategoryBreakdown）の注記とそろえる。総合スコアを出さないときは出さない。
      */}
      {overallScore !== null && (
        <Typography variant="caption" sx={{ color: textMuted, display: 'block', mb: 1.5 }}>
          AIが回答から評価した参考値です。
        </Typography>
      )}
      <Typography variant="body2" sx={{ color: textSecondary, lineHeight: 1.8, whiteSpace: 'pre-line' }}>
        {summaryText || '要約がありません'}
      </Typography>
    </Paper>
  )
}

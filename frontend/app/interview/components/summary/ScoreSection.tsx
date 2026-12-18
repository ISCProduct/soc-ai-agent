import { Box, Button, LinearProgress, Paper, Stack, Typography } from '@mui/material'
import { UI } from '@/lib/design/tokens'
import { transcriptElementId } from '../../hooks/useInterviewEvidence'
import type { SummaryColors } from './summaryColors'

const SCORE_LABELS: Record<string, string> = {
  logic: '論理性',
  specificity: '具体性',
  ownership: '主体性',
  communication: 'コミュニケーション力',
  enthusiasm: '積極性・熱意',
}

interface Props {
  sessionId: number
  scores: Record<string, number> | null
  evidence: Record<string, string> | null
  evidenceUtteranceIDs: Record<string, number>
  canShowUtterance: boolean
  isTranscriptOpen: boolean
  sourceLoading: boolean
  showEvidenceUtterance: (utteranceId: number) => Promise<void>
  onPlayEvidence?: (utteranceId: number) => void
  colors: SummaryColors
}

export default function ScoreSection({
  sessionId, scores, evidence, evidenceUtteranceIDs, canShowUtterance,
  isTranscriptOpen, sourceLoading, showEvidenceUtterance, onPlayEvidence, colors,
}: Props) {
  const { isDark, paperBg, paperBorder, textPrimary, textSecondary, textMuted } = colors
  const scoreEntries = Object.entries(scores ?? {})
  if (!scoreEntries.length) return null

  // 改善点から読めるよう、従来どおり表示順は order で調整する。
  return (
    <Paper sx={{ bgcolor: paperBg, border: paperBorder, p: 3, borderRadius: 2, order: 3 }}>
      <Typography sx={{ color: textPrimary, fontWeight: 700, mb: 2 }}>評価の内訳</Typography>
      <Stack spacing={1.5}>
        {scoreEntries.map(([key, value]) => (
          <Box key={key}>
            <Box sx={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', mb: 0.5 }}>
              <Typography variant="body2" sx={{ color: textSecondary }}>
                {SCORE_LABELS[key] ?? key}
              </Typography>
              <Typography variant="body2" sx={{ fontWeight: 700, color: UI.mark }}>
                {value} / 5
              </Typography>
            </Box>
            <LinearProgress
              variant="determinate"
              value={value * 20}
              sx={{
                height: 6,
                borderRadius: 3,
                bgcolor: isDark ? '#3c4043' : UI.ruleSoft,
                '& .MuiLinearProgress-bar': { bgcolor: UI.mark, borderRadius: 3 },
              }}
            />
            {evidence?.[key] && (
              <Box sx={{ mt: 0.5 }}>
                <Typography variant="caption" sx={{ color: textMuted, display: 'block', lineHeight: 1.5 }}>
                  「{evidence[key]}」
                </Typography>
                {/* 発話ログが無く取得もできない（userId なし）場合はボタンを出さない */}
                {evidenceUtteranceIDs[key] && canShowUtterance && (
                  <Button
                    size="small"
                    disabled={sourceLoading}
                    aria-label={`${SCORE_LABELS[key] ?? key}の根拠発言を見る`}
                    aria-controls={transcriptElementId(sessionId)}
                    aria-expanded={isTranscriptOpen}
                    onClick={() => void showEvidenceUtterance(evidenceUtteranceIDs[key])}
                    sx={{ mt: 0.25, minHeight: 36, px: 0.5, color: isDark ? '#8ab4f8' : '#1d4ed8', textTransform: 'none' }}
                  >
                    {sourceLoading ? '発言を読み込み中...' : '発言を見る'}
                  </Button>
                )}
                {onPlayEvidence && evidenceUtteranceIDs[key] ? (
                  <Button
                    size="small"
                    aria-label={`${SCORE_LABELS[key] ?? key}の根拠を録画で再生`}
                    onClick={() => onPlayEvidence(evidenceUtteranceIDs[key])}
                    sx={{ mt: 0.25, minHeight: 36, px: 0.5, color: isDark ? '#8ab4f8' : '#1d4ed8', textTransform: 'none' }}
                  >
                    録画のこのあたりを再生
                  </Button>
                ) : null}
              </Box>
            )}
          </Box>
        ))}
      </Stack>
    </Paper>
  )
}

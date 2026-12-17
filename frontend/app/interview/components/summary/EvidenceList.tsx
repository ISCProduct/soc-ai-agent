import { Box, Button, Paper, Stack, Typography } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { UI } from '@/lib/design/tokens'
import type { InterviewUtterance } from '@/lib/interview'
import { transcriptElementId, utteranceElementId } from '../../hooks/useInterviewEvidence'
import type { SummaryColors } from './summaryColors'

interface Props {
  sessionId: number
  sourceUtterances: InterviewUtterance[] | null
  sourceError: string | null
  activeUtteranceId: number | null
  onRetry: () => void
  colors: SummaryColors
}

export default function EvidenceList({
  sessionId, sourceUtterances, sourceError, activeUtteranceId, onRetry, colors,
}: Props) {
  const { isDark, paperBg, paperBorder, textPrimary, textSecondary, textMuted } = colors

  return (
    <>
      {sourceError && (
        <Alert
          severity="error"
          action={
            <Button
              color="inherit"
              size="small"
              onClick={onRetry}
            >
              再試行
            </Button>
          }
        >
          {sourceError}
        </Alert>
      )}

      {sourceUtterances !== null && activeUtteranceId !== null && (
        <Paper
          id={transcriptElementId(sessionId)}
          role="region"
          aria-label="面接発話ログ"
          sx={{ bgcolor: paperBg, border: paperBorder, p: 2, borderRadius: 2 }}
        >
          <Typography sx={{ color: textPrimary, fontWeight: 700, mb: 1.5 }}>発話ログ</Typography>
          {sourceUtterances.length > 0 && !sourceUtterances.some((utterance) => utterance.id === activeUtteranceId) && (
            <Alert role="alert" severity="warning" sx={{ mb: 1.5 }}>該当発言が見つかりません。</Alert>
          )}
          {sourceUtterances.length === 0 ? (
            <Typography variant="body2" sx={{ color: textMuted }}>この面接の発話ログはありません。</Typography>
          ) : (
            <Stack spacing={1} sx={{ maxHeight: 360, overflowY: 'auto' }}>
              {sourceUtterances.map((utterance) => (
                <Box
                  key={utterance.id}
                  id={utteranceElementId(sessionId, utterance.id)}
                  tabIndex={utterance.id === activeUtteranceId ? -1 : undefined}
                  aria-current={utterance.id === activeUtteranceId ? 'location' : undefined}
                  sx={{
                    display: 'flex',
                    flexDirection: 'column',
                    alignItems: utterance.role === 'ai' ? 'flex-start' : 'flex-end',
                    borderRadius: 1,
                    outline: utterance.id === activeUtteranceId
                      ? `2px solid ${isDark ? '#8ab4f8' : '#1d4ed8'}`
                      : 'none',
                    p: utterance.id === activeUtteranceId ? 1 : 0,
                  }}
                >
                  <Typography variant="caption" sx={{ fontWeight: 700, color: textMuted, mb: 0.25 }}>
                    {utterance.role === 'ai' ? '面接官AI' : 'あなた'}
                  </Typography>
                  <Typography
                    variant="body2"
                    sx={{
                      maxWidth: '95%',
                      borderRadius: 1,
                      px: 1.25,
                      py: 0.75,
                      bgcolor: utterance.role === 'ai'
                        ? (isDark ? '#3c4043' : UI.tint)
                        : (isDark ? 'rgba(138,180,248,0.12)' : 'rgba(29,78,216,0.08)'),
                      color: textSecondary,
                      lineHeight: 1.6,
                      whiteSpace: 'pre-wrap',
                      overflowWrap: 'anywhere',
                    }}
                  >
                    {utterance.text}
                  </Typography>
                </Box>
              ))}
            </Stack>
          )}
        </Paper>
      )}
    </>
  )
}

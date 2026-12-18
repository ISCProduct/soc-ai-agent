import { useEffect, useState } from 'react'
import { Box, CircularProgress, Divider, IconButton, Paper, Stack, Tooltip, Typography } from '@mui/material'
import CheckIcon from '@mui/icons-material/Check'
import ContentCopyIcon from '@mui/icons-material/ContentCopy'
import { Alert } from '@/components/common/Alert'
import { ErrorState } from '@/components/common/ErrorState'
import { UI } from '@/lib/design/tokens'
import { interviewApi, type PhraseSuggestion } from '@/lib/interview'
import { useCopyFeedback } from '../../hooks/useCopyFeedback'
import type { SummaryColors } from './summaryColors'

interface Props {
  sessionId: number
  userId?: number
  colors: SummaryColors
}

export default function PhraseSuggestions({ sessionId, userId, colors }: Props) {
  const { isDark, paperBg, paperBorder, textPrimary, textSecondary, textMuted } = colors
  const [suggestionsAttempt, setSuggestionsAttempt] = useState(0)
  const [suggestions, setSuggestions] = useState<PhraseSuggestion[] | null>(null)
  const [suggestionsLoading, setSuggestionsLoading] = useState(false)
  const [suggestionsError, setSuggestionsError] = useState<string | null>(null)
  const { copiedIdx, copyError, handleCopy } = useCopyFeedback()

  useEffect(() => {
    if (!userId || !sessionId) return
    let active = true
    setSuggestionsLoading(true)
    setSuggestionsError(null)
    interviewApi.getPhraseSuggestions(sessionId, userId)
      .then((data) => { if (active) setSuggestions(data) })
      .catch(() => {
        if (!active) return
        setSuggestions(null)
        setSuggestionsError('言い換え提案の取得に失敗しました')
      })
      .finally(() => { if (active) setSuggestionsLoading(false) })
    return () => { active = false }
  }, [sessionId, userId, suggestionsAttempt])

  if (!userId) return null

  return (
    <Paper sx={{ bgcolor: paperBg, border: paperBorder, p: 3, borderRadius: 2 }}>
      <Typography sx={{ color: textPrimary, fontWeight: 700, mb: 2 }}>言い換え提案</Typography>
      {suggestionsLoading ? (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5 }}>
          <CircularProgress size={18} sx={{ color: UI.mark }} />
          <Typography variant="body2" sx={{ color: textMuted }}>分析中...</Typography>
        </Box>
      ) : suggestionsError ? (
        <ErrorState title={suggestionsError} onRetry={() => setSuggestionsAttempt((attempt) => attempt + 1)} />
      ) : suggestions && suggestions.length > 0 ? (
        <>
          {copyError && (
            <Alert severity="warning" role="alert" sx={{ mb: 1.5 }}>
              コピーできませんでした。文章を選択して、手でコピーしてください。
            </Alert>
          )}
          <Stack spacing={2}>
            {suggestions.map((item, i) => (
              <Box key={i}>
                <Typography variant="body2" sx={{ color: textMuted, mb: 0.5 }}>元の表現</Typography>
                <Typography
                  variant="body2"
                  sx={{
                    color: textSecondary,
                    bgcolor: isDark ? '#3c4043' : UI.tint,
                    borderRadius: 1,
                    px: 1.5,
                    py: 0.75,
                    mb: 1,
                    fontStyle: 'italic',
                  }}
                >
                  「{item.original}」
                </Typography>
                <Typography variant="body2" sx={{ color: textMuted, mb: 0.5 }}>言い換え候補</Typography>
                <Stack spacing={0.75}>
                  {item.suggestions.map((s, j) => {
                    const copyKey = i * 100 + j
                    return (
                      <Box
                        key={j}
                        sx={{
                          display: 'flex',
                          alignItems: 'center',
                          justifyContent: 'space-between',
                          gap: 1,
                          bgcolor: isDark ? '#2a3a2a' : '#f0fdf4',
                          border: `1px solid ${isDark ? '#34a85330' : '#bbf7d0'}`,
                          borderRadius: 1,
                          px: 1.5,
                          py: 0.75,
                        }}
                      >
                        <Typography variant="body2" sx={{ color: isDark ? '#81c995' : '#15803d', flex: 1 }}>
                          {s}
                        </Typography>
                        <Tooltip title={copiedIdx === copyKey ? 'コピーしました' : 'コピー'}>
                          <IconButton
                            size="small"
                            onClick={() => handleCopy(s, copyKey)}
                            aria-label="要約をコピー"
                            sx={{ p: 0.5, color: isDark ? UI.nightMuted : UI.inkFaint }}
                          >
                            {copiedIdx === copyKey
                              ? <CheckIcon sx={{ fontSize: 16, color: '#34a853' }} />
                              : <ContentCopyIcon sx={{ fontSize: 16 }} />
                            }
                          </IconButton>
                        </Tooltip>
                      </Box>
                    )
                  })}
                </Stack>
                {i < suggestions.length - 1 && <Divider sx={{ mt: 2, borderColor: isDark ? 'rgba(255,255,255,0.06)' : UI.tint }} />}
              </Box>
            ))}
          </Stack>
        </>
      ) : suggestions !== null ? (
        <Typography variant="body2" sx={{ color: textMuted }}>提案はありません。</Typography>
      ) : null}
    </Paper>
  )
}

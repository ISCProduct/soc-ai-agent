'use client'

import { ErrorState } from '@/components/common/ErrorState'
import { useEffect, useRef, useState } from 'react'
import {
  Box,
  Chip,
  CircularProgress,
  Divider,
  IconButton,
  LinearProgress,
  Paper,
  Stack,
  Tooltip,
  Typography,
  Button,
} from '@mui/material'
import { Alert } from '@/components/common/Alert'
import CheckIcon from '@mui/icons-material/Check'
import ContentCopyIcon from '@mui/icons-material/ContentCopy'
import { InterviewReport, InterviewUtterance, PhraseSuggestion, interviewApi } from '@/lib/interview'
import { parseJsonSafe } from '@/lib/interview/utils'
import QuestionCategoryBreakdown from './QuestionCategoryBreakdown'

import { UI } from '@/lib/design/tokens'
import { NIGHT_SURFACE_ATTR } from '@/lib/student-theme'

const SCORE_LABELS: Record<string, string> = {
  logic: '論理性',
  specificity: '具体性',
  ownership: '主体性',
  communication: 'コミュニケーション力',
  enthusiasm: '積極性・熱意',
}

interface Props {
  report: InterviewReport
  utterances?: InterviewUtterance[]
  userId?: number
  /** dark = dark background (finished screen), light = light background (history page) */
  theme?: 'dark' | 'light'
  /** 評価根拠の発話を、本人の録画のその位置から再生する */
  onPlayEvidence?: (utteranceId: number) => void
}

export default function InterviewSummary({ report, utterances, userId, theme = 'dark', onPlayEvidence }: Props) {
  const isDark = theme === 'dark'
  const paperBg = isDark ? UI.nightPanel : '#fff'
  const paperBorder = isDark ? '1px solid rgba(255,255,255,0.08)' : `1px solid ${UI.ruleSoft}`
  const textPrimary = isDark ? UI.nightInk : UI.ink
  const textSecondary = isDark ? UI.nightSoft : UI.inkSoft
  const textMuted = isDark ? UI.nightMuted : UI.inkFaint

  const [suggestionsAttempt, setSuggestionsAttempt] = useState(0)
  const [suggestions, setSuggestions] = useState<PhraseSuggestion[] | null>(null)
  const [suggestionsLoading, setSuggestionsLoading] = useState(false)
  const [suggestionsError, setSuggestionsError] = useState<string | null>(null)
  const [copiedIdx, setCopiedIdx] = useState<number | null>(null)
  const [copyError, setCopyError] = useState(false)
  const [sourceUtterances, setSourceUtterances] = useState<InterviewUtterance[] | null>(utterances ?? null)
  const [sourceLoading, setSourceLoading] = useState(false)
  const [sourceError, setSourceError] = useState<string | null>(null)
  const [activeUtteranceId, setActiveUtteranceId] = useState<number | null>(null)
  const sourceRequestId = useRef(0)

  useEffect(() => {
    if (!userId || !report.session_id) return
    let active = true
    setSuggestionsLoading(true)
    setSuggestionsError(null)
    interviewApi.getPhraseSuggestions(report.session_id, userId)
      .then((data) => { if (active) setSuggestions(data) })
      .catch(() => {
        if (!active) return
        setSuggestions(null)
        setSuggestionsError('言い換え提案の取得に失敗しました')
      })
      .finally(() => { if (active) setSuggestionsLoading(false) })
    return () => { active = false }
  }, [report.session_id, userId, suggestionsAttempt])

  useEffect(() => {
    sourceRequestId.current += 1
    setSourceUtterances(utterances ?? null)
    setSourceLoading(false)
    setActiveUtteranceId(null)
    setSourceError(null)
    return () => {
      sourceRequestId.current += 1
    }
  }, [report.session_id, utterances])

  useEffect(() => {
    if (activeUtteranceId === null || sourceUtterances === null) return
    const target = document.getElementById(utteranceElementId(report.session_id, activeUtteranceId))
    target?.focus({ preventScroll: true })
    target?.scrollIntoView?.({ behavior: 'smooth', block: 'center' })
  }, [activeUtteranceId, report.session_id, sourceUtterances])

  const showEvidenceUtterance = async (utteranceId: number) => {
    setActiveUtteranceId(utteranceId)
    setSourceError(null)
    if (sourceUtterances !== null || !userId) return

    const requestId = ++sourceRequestId.current
    setSourceLoading(true)
    try {
      const detail = await interviewApi.getDetail(report.session_id, userId)
      if (requestId !== sourceRequestId.current) return
      setSourceUtterances(detail.utterances)
    } catch {
      if (requestId !== sourceRequestId.current) return
      setSourceError('面接ログを取得できませんでした。通信状態を確認して再試行してください。')
    } finally {
      if (requestId === sourceRequestId.current) setSourceLoading(false)
    }
  }

  const handleCopy = async (text: string, idx: number) => {
    try {
      await navigator.clipboard.writeText(text)
    } catch {
      // 権限拒否・非 HTTPS など。コピー済みの表示は出さず、手でコピーできることを伝える
      setCopyError(true)
      setTimeout(() => setCopyError(false), 4000)
      return
    }
    setCopyError(false)
    setCopiedIdx(idx)
    setTimeout(() => setCopiedIdx(null), 2000)
  }

  const scores = parseJsonSafe(report.scores_json) as Record<string, number> | null
  const evidence = parseJsonSafe(report.evidence_json) as Record<string, string> | null
  const evidenceUtteranceIDs = parsePositiveNumberMap(report.evidence_utterance_ids_json)
  const strengths = parseJsonSafe(report.strengths_json) as string[] | null
  const improvements = parseJsonSafe(report.improvements_json) as string[] | null

  // Calculate overall score (average of all categories)
  // 空オブジェクトは truthy なので、件数を見ないと 0/0 で NaN が「NaN / 5」と表示される
  const scoreValues = scores ? Object.values(scores) : []
  const overallScore = scoreValues.length > 0
    ? Math.round((scoreValues.reduce((s, v) => s + v, 0) / scoreValues.length) * 10) / 10
    : null

  return (
    // AIの生成文に空白を含まない長い文字列（URLなど）が混じると、既定の
    // overflow-wrap では折り返さずページ全体が横にはみ出す（#1863）。
    // overflow-wrap は継承するので、根で一度指定すれば配下の文に効く。
    <Stack spacing={2} sx={{ overflowWrap: 'anywhere' }} {...(isDark ? NIGHT_SURFACE_ATTR : {})}>
      {/* Summary text */}
      <Paper sx={{ bgcolor: paperBg, border: paperBorder, p: 3, borderRadius: 2 }}>
        <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', mb: 1.5 }}>
          <Typography sx={{ color: UI.mark, fontWeight: 700 }}>総合評価</Typography>
          {overallScore !== null && (
            <Chip
              label={`${overallScore} / 5`}
              size="small"
              sx={{ bgcolor: UI.mark, color: '#fff', fontWeight: 700, fontSize: 13 }}
            />
          )}
        </Box>
        <Typography variant="body2" sx={{ color: textSecondary, lineHeight: 1.8, whiteSpace: 'pre-line' }}>
          {report.summary_text || '要約がありません'}
        </Typography>
      </Paper>

      {/*
        評価の内訳は後ろへ回す。練習で次に動くのは「何を直すか」であって、
        5項目のスコアを眺めることではない。JSXは動かさず order で並べ替える。
      */}
      {scoreValues.length > 0 && (
        <Paper sx={{ bgcolor: paperBg, border: paperBorder, p: 3, borderRadius: 2, order: 3 }}>
          <Typography sx={{ color: textPrimary, fontWeight: 700, mb: 2 }}>評価の内訳</Typography>
          <Stack spacing={1.5}>
            {Object.entries(scores ?? {}).map(([key, value]) => (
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
                    {evidenceUtteranceIDs[key] && (sourceUtterances !== null || Boolean(userId)) && (
                      <Button
                        size="small"
                        disabled={sourceLoading}
                        aria-label={`${SCORE_LABELS[key] ?? key}の根拠発言を見る`}
                        aria-controls={`interview-transcript-${report.session_id}`}
                        aria-expanded={sourceUtterances !== null && activeUtteranceId !== null}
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
      )}

      {sourceError && (
        <ErrorState
          title={sourceError}
          onRetry={activeUtteranceId === null ? undefined : () => void showEvidenceUtterance(activeUtteranceId)}
          retryLabel="再試行"
        />
      )}

      {sourceUtterances !== null && activeUtteranceId !== null && (
        <Paper
          id={`interview-transcript-${report.session_id}`}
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
                  id={utteranceElementId(report.session_id, utterance.id)}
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

      {/* 強み・改善点。改善点を先に読ませる（強みはその後ろで足りる） */}
      {(strengths?.length || improvements?.length) ? (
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
              <Typography sx={{ color: '#34a853', fontWeight: 700, mb: 1.5 }}>強み</Typography>
              <Stack spacing={1}>
                {strengths.map((s, i) => (
                  <Box key={i} sx={{ display: 'flex', alignItems: 'flex-start', gap: 1 }}>
                    <Typography sx={{ color: '#34a853', fontSize: 16, lineHeight: 1.4, flexShrink: 0 }}>✓</Typography>
                    <Typography variant="body2" sx={{ color: textSecondary, lineHeight: 1.6 }}>{s}</Typography>
                  </Box>
                ))}
              </Stack>
            </Paper>
          )}
          {improvements && improvements.length > 0 && (
            <Paper sx={{ bgcolor: paperBg, border: paperBorder, p: 3, borderRadius: 2 }}>
              <Typography sx={{ color: '#fbbc04', fontWeight: 700, mb: 1.5 }}>改善点</Typography>
              <Stack spacing={1}>
                {improvements.map((item, i) => (
                  <Box key={i} sx={{ display: 'flex', alignItems: 'flex-start', gap: 1 }}>
                    {/*
                      「→」をやめた。矢印は「次に進む」を意味するが、
                      ここは改善点の列挙で順序も遷移も無い。
                    */}
                    <Typography sx={{ color: '#fbbc04', fontSize: 16, lineHeight: 1.4, flexShrink: 0 }}>・</Typography>
                    <Typography variant="body2" sx={{ color: textSecondary, lineHeight: 1.6 }}>{item}</Typography>
                  </Box>
                ))}
              </Stack>
            </Paper>
          )}
        </Box>
      ) : null}

      {/* 質問の種類ごとの評価（SOCAIAGENT-610）。改善点の次に読ませる */}
      <QuestionCategoryBreakdown
        json={report.category_breakdown_json}
        paperBg={paperBg}
        paperBorder={paperBorder}
        textPrimary={textPrimary}
        textSecondary={textSecondary}
        textMuted={textMuted}
      />

      {/* Phrase Suggestions */}
      {userId && (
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
      )}
    </Stack>
  )
}

function parsePositiveNumberMap(value?: string | null): Record<string, number> {
  const parsed = parseJsonSafe(value ?? undefined)
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {}

  const result: Record<string, number> = {}
  for (const [key, id] of Object.entries(parsed as Record<string, unknown>)) {
    if (typeof id === 'number' && Number.isSafeInteger(id) && id > 0) {
      result[key] = id
    }
  }
  return result
}

function utteranceElementId(sessionId: number, utteranceId: number): string {
  return `interview-utterance-${sessionId}-${utteranceId}`
}

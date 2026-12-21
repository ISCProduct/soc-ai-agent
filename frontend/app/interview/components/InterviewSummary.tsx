'use client'

import { Stack } from '@mui/material'
import type { InterviewReport, InterviewUtterance } from '@/lib/interview'
import { parseJsonSafe } from '@/lib/interview/utils'
import { useStudentTheme } from '@/components/providers/MuiProvider'
import { NIGHT_SURFACE_ATTR } from '@/lib/student-theme'
import { useInterviewEvidence } from '../hooks/useInterviewEvidence'
import QuestionCategoryBreakdown from './QuestionCategoryBreakdown'
import EvidenceList from './summary/EvidenceList'
import PhraseSuggestions from './summary/PhraseSuggestions'
import ScoreSection from './summary/ScoreSection'
import SummaryHighlights from './summary/SummaryHighlights'
import SummaryText from './summary/SummaryText'
import { getSummaryColors } from './summary/summaryColors'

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
  const { mode } = useStudentTheme()
  const colors = getSummaryColors(mode, theme)
  const sessionId = report.session_id
  const {
    sourceUtterances, sourceLoading, sourceError, activeUtteranceId, showEvidenceUtterance,
  } = useInterviewEvidence(sessionId, utterances, userId)

  const scores = parseJsonSafe(report.scores_json) as Record<string, number> | null
  const evidence = parseJsonSafe(report.evidence_json) as Record<string, string> | null
  const evidenceUtteranceIDs = parsePositiveNumberMap(report.evidence_utterance_ids_json)
  const strengths = parseJsonSafe(report.strengths_json) as string[] | null
  const improvements = parseJsonSafe(report.improvements_json) as string[] | null

  return (
    // 空白のない長い生成文でも、要約全体が画面幅に収まるようにする（#1863）。
    <Stack spacing={2} sx={{ overflowWrap: 'anywhere' }} {...(colors.isDark ? NIGHT_SURFACE_ATTR : {})}>
      <SummaryText summaryText={report.summary_text} scores={scores} colors={colors} />
      <ScoreSection
        sessionId={sessionId}
        scores={scores}
        evidence={evidence}
        evidenceUtteranceIDs={evidenceUtteranceIDs}
        canShowUtterance={sourceUtterances !== null || Boolean(userId)}
        isTranscriptOpen={sourceUtterances !== null && activeUtteranceId !== null}
        sourceLoading={sourceLoading}
        showEvidenceUtterance={showEvidenceUtterance}
        onPlayEvidence={onPlayEvidence}
        colors={colors}
      />
      <EvidenceList
        sessionId={sessionId}
        sourceUtterances={sourceUtterances}
        sourceError={sourceError}
        activeUtteranceId={activeUtteranceId}
        onRetry={() => {
          if (activeUtteranceId !== null) void showEvidenceUtterance(activeUtteranceId)
        }}
        colors={colors}
      />
      <SummaryHighlights strengths={strengths} improvements={improvements} colors={colors} />
      <QuestionCategoryBreakdown json={report.category_breakdown_json} {...colors} weakAccent={colors.weakCategory} />
      <PhraseSuggestions sessionId={sessionId} userId={userId} colors={colors} />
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

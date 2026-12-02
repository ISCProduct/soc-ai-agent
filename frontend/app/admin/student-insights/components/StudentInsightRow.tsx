'use client'

import { Fragment } from 'react'
import NextLink from 'next/link'
import { Button, Chip, Collapse, Link as MuiLink, Stack, TableCell, TableRow, Typography } from '@mui/material'
import { ScoreBar } from '@/components/admin/ScoreBar'
import {
  displayCategories,
  displayIndustries,
  displayTypeLabel,
  INACTIVE_DAYS,
  isInactive,
  lastActivityLabel,
  lowMatchApplications,
  resumeAttentionLabel,
  NO_DATA_LABEL,
  type StudentTendency,
} from '@/lib/admin/student-insights'
import { guidanceKey, type GuidanceKind } from '../useStudentTendencies'

/** 一覧の列の数（空の行・開いたときの行で使う） */
export const STUDENT_COLUMNS = 6

/** 生徒1人分の行と、「スコアを見る」で開く詳しいスコアの行 */
export function StudentInsightRow({
  student: s,
  now,
  schoolId,
  open,
  onToggle,
  sendingKeys,
  sentKeys,
  onSendGuidance,
}: {
  student: StudentTendency
  /** 未活動の判定の基準時刻（描画のたびに同じ値を使う） */
  now: Date
  schoolId: number | undefined
  open: boolean
  onToggle: () => void
  sendingKeys: Set<string>
  sentKeys: Set<string>
  onSendGuidance: (s: StudentTendency, kind: GuidanceKind) => void
}) {
  const categories = displayCategories(s)
  const industries = displayIndustries(s)
  const typeLabel = displayTypeLabel(s)
  const noData = typeLabel === NO_DATA_LABEL
  const lowMatches = lowMatchApplications(s)
  const resumeLabel = resumeAttentionLabel(s)
  const inactive = isInactive(s, now)
  const canGuideLowMatch = lowMatches.length > 0
  const canGuideResume = Boolean(resumeLabel)
  const lowMatchKey = guidanceKey(s.user_id, 'low_match')
  const resumeKey = guidanceKey(s.user_id, 'resume')
  const lowMatchSent = sentKeys.has(lowMatchKey)
  const resumeSent = sentKeys.has(resumeKey)
  const detailId = `student-detail-${s.user_id}`
  return (
    <Fragment>
      <TableRow hover>
        <TableCell>
          {/* 個別画面へ。担当校は URL で引き継ぐ（個別画面では選び直させない / #1531） */}
          <MuiLink
            component={NextLink}
            href={`/admin/student-insights/${s.user_id}${schoolId !== undefined ? `?school_id=${schoolId}` : ''}`}
            fontWeight={500}
            underline="hover"
          >
            {s.name || '—'}
          </MuiLink>
          <Typography variant="body2" color="text.secondary">{s.email}</Typography>
        </TableCell>
        <TableCell>
          <Typography variant="body2" fontWeight={inactive ? 700 : 400}>
            {lastActivityLabel(s, now)}
          </Typography>
          {inactive && (
            <Typography variant="caption" color="text.secondary">
              {`最近${INACTIVE_DAYS}日間、活動がありません`}
            </Typography>
          )}
        </TableCell>
        <TableCell>
          <Chip
            label={typeLabel}
            size="small"
            variant={noData ? 'outlined' : 'filled'}
            color={noData ? 'default' : 'primary'}
          />
        </TableCell>
        <TableCell>
          {lowMatches.length === 0 && !resumeLabel ? (
            <Typography variant="body2" color="text.secondary">—</Typography>
          ) : (
            <Stack spacing={0.5} sx={{ minWidth: 180 }}>
              {lowMatches.map((a, i) => (
                <Chip
                  key={`${a.company_name}-${i}`}
                  label={`低マッチの応募: ${a.company_name}（${Math.round(a.match_score)}）`}
                  size="small"
                  color="warning"
                  variant="outlined"
                />
              ))}
              {resumeLabel && (
                <Chip label={`履歴書: ${resumeLabel}`} size="small" color="warning" variant="outlined" />
              )}
            </Stack>
          )}
        </TableCell>
        <TableCell>
          <Stack spacing={0.5} sx={{ minWidth: 180 }}>
            {canGuideLowMatch && (
              <Button
                variant="outlined"
                disabled={sendingKeys.has(lowMatchKey) || lowMatchSent}
                onClick={() => onSendGuidance(s, 'low_match')}
              >
                {lowMatchSent ? '送信済（学生のホームに表示中）' : '応募先の見直しを案内する'}
              </Button>
            )}
            {canGuideResume && (
              <Button
                variant="outlined"
                color="warning"
                disabled={sendingKeys.has(resumeKey) || resumeSent}
                onClick={() => onSendGuidance(s, 'resume')}
              >
                {resumeSent ? '送信済（学生のホームに表示中）' : '履歴書の見直しを案内する'}
              </Button>
            )}
            {!canGuideLowMatch && !canGuideResume && (
              <Typography variant="body2" color="text.secondary">—</Typography>
            )}
          </Stack>
        </TableCell>
        <TableCell>
          <Button
            aria-expanded={open}
            aria-controls={detailId}
            onClick={onToggle}
          >
            {open ? '閉じる' : 'スコアを見る'}
          </Button>
        </TableCell>
      </TableRow>
      <TableRow>
        <TableCell colSpan={STUDENT_COLUMNS} sx={{ py: 0, borderBottom: open ? undefined : 'none' }}>
          <Collapse in={open} unmountOnExit>
            <Stack id={detailId} direction={{ xs: 'column', md: 'row' }} spacing={4} sx={{ py: 2 }}>
              <Stack spacing={0.75} sx={{ minWidth: 220 }}>
                <Typography variant="subtitle2">上位カテゴリ</Typography>
                {categories.length === 0 ? (
                  <Typography variant="body2" color="text.secondary">まだ計測されていません</Typography>
                ) : categories.map((c) => (
                  <ScoreBar key={c.category} label={c.category} score={c.score} />
                ))}
              </Stack>
              <Stack spacing={0.75} sx={{ minWidth: 220 }}>
                <Typography variant="subtitle2">向いている業界 TOP3</Typography>
                {industries.length === 0 ? (
                  <Typography variant="body2" color="text.secondary">まだ計測されていません</Typography>
                ) : industries.map((i) => (
                  <ScoreBar key={i.industry_id} label={i.industry_name} score={i.score} color="secondary.main" />
                ))}
              </Stack>
            </Stack>
          </Collapse>
        </TableCell>
      </TableRow>
    </Fragment>
  )
}

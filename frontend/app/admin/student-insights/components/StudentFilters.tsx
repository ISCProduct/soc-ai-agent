'use client'

import { Checkbox, FormControlLabel, InputAdornment, Stack, TextField } from '@mui/material'
import SearchIcon from '@mui/icons-material/Search'
import { SchoolFilterSelect } from '@/components/admin/SchoolFilterSelect'
import type { SchoolAccessResolution } from '@/lib/admin/school-access'
import { INACTIVE_DAYS } from '@/lib/admin/student-insights'
import { LOW_MATCH_THRESHOLD } from '@/lib/low-match'

/**
 * 生徒の一覧の検索と絞り込み。どれを変えても1ページ目に戻すのは、呼び出し側の on〜 で行う。
 * タブレット幅以下では折り返す（UI監査 R4 / #1573）
 */
export function StudentFilters({
  query,
  onQueryChange,
  schoolId,
  onSchoolChange,
  onSchoolResolved,
  inactiveOnly,
  onInactiveOnlyChange,
  lowMatchOnly,
  onLowMatchOnlyChange,
  resumeNeedsAttentionOnly,
  onResumeNeedsAttentionOnlyChange,
}: {
  query: string
  onQueryChange: (value: string) => void
  schoolId: number | undefined
  onSchoolChange: (id: number | undefined) => void
  onSchoolResolved: (result: SchoolAccessResolution) => void
  inactiveOnly: boolean
  onInactiveOnlyChange: (checked: boolean) => void
  lowMatchOnly: boolean
  onLowMatchOnlyChange: (checked: boolean) => void
  resumeNeedsAttentionOnly: boolean
  onResumeNeedsAttentionOnlyChange: (checked: boolean) => void
}) {
  return (
    <Stack direction="row" useFlexGap spacing={2} mb={2} sx={{ flexWrap: 'wrap', alignItems: 'center' }}>
      <TextField
        placeholder="氏名・メール・学校名で検索"
        inputProps={{ 'aria-label': '氏名・メール・学校名で検索' }}
        value={query}
        onChange={(e) => onQueryChange(e.target.value)}
        sx={{ flex: '1 1 240px' }}
        InputProps={{
          startAdornment: <InputAdornment position="start"><SearchIcon fontSize="small" /></InputAdornment>,
        }}
      />
      <SchoolFilterSelect value={schoolId} onChange={onSchoolChange} onResolved={onSchoolResolved} />
      <FormControlLabel
        control={
          <Checkbox
            checked={inactiveOnly}
            onChange={(e) => onInactiveOnlyChange(e.target.checked)}
          />
        }
        label={`最近${INACTIVE_DAYS}日間、活動がない生徒のみ`}
        slotProps={{ typography: { variant: 'body2' } }}
        sx={{ minHeight: 44 }}
      />
      <FormControlLabel
        control={
          <Checkbox
            checked={lowMatchOnly}
            onChange={(e) => onLowMatchOnlyChange(e.target.checked)}
          />
        }
        label={`マッチ度${LOW_MATCH_THRESHOLD}未満の応募がある生徒のみ`}
        slotProps={{ typography: { variant: 'body2' } }}
        sx={{ minHeight: 44 }}
      />
      <FormControlLabel
        control={
          <Checkbox
            checked={resumeNeedsAttentionOnly}
            onChange={(e) => onResumeNeedsAttentionOnlyChange(e.target.checked)}
          />
        }
        label="履歴書要対応の生徒のみ"
        slotProps={{ typography: { variant: 'body2' } }}
        sx={{ minHeight: 44 }}
      />
    </Stack>
  )
}

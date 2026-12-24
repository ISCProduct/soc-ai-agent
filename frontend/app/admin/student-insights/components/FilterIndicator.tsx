'use client'

import { Alert, Button, Chip, Stack, Typography } from '@mui/material'

/**
 * 絞り込み中であることと全体の件数を一覧の上に示し、1操作で全体に戻せるようにする（SOCAIAGENT-1043）。
 * 絞り込みが無いときは何も出さない。role="status" で適用中の条件と件数を読み上げる。
 * 「全体に戻す」は検索語を含む全条件を外す（担当校の選択は絞り込みではないので残す）。
 */
export function FilterIndicator({
  conditions,
  total,
  overallTotal,
  loading,
  failed,
  hasNoData,
  onClear,
}: {
  conditions: string[]
  total: number
  /** 絞り込み前の全体件数。取得できていなければ null */
  overallTotal: number | null
  loading: boolean
  /** 一覧の取得に失敗したとき true。「該当 0人」と誤解されないよう件数を出さない */
  failed: boolean
  /** いま表示中の一覧に「分析データ不足」の生徒がいるか */
  hasNoData: boolean
  onClear: () => void
}) {
  if (conditions.length === 0) return null
  return (
    <Alert
      severity="info"
      role="status"
      data-testid="student-filter-indicator"
      sx={{ mb: 2 }}
      action={<Button color="inherit" size="small" onClick={onClear} sx={{ minHeight: 44 }}>全体に戻す</Button>}
    >
      <Stack direction="row" useFlexGap spacing={1} sx={{ flexWrap: 'wrap', alignItems: 'center' }}>
        <Typography variant="body2" fontWeight={700}>絞り込み中:</Typography>
        {conditions.map((c) => <Chip key={c} label={c} size="small" />)}
        {!loading && !failed && (
          <Typography variant="body2">
            {overallTotal === null ? `該当 ${total}人` : `該当 ${total}人 / 全体 ${overallTotal}人`}
          </Typography>
        )}
      </Stack>
      {hasNoData && (
        <Typography variant="caption" component="p" sx={{ mt: 0.5 }}>
          「分析データ不足」の生徒は、支援の要否や活動状況を判断できません。
        </Typography>
      )}
    </Alert>
  )
}

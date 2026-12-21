import { Box, LinearProgress, Paper, Stack, Typography } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { formatDate } from '@/lib/i18n/format'
import { UI } from '@/lib/design/tokens'
import type { ReviewResult } from '../types'

// ScoreDelta は同一設問の前回スコアとの差（#1531）。
// 前回が無い項目は何も出さない。0 を出すと「評価された結果の±0」と
// 「比べる相手がいない」が区別できなくなる。
function ScoreDelta({ current, previous }: { current: number; previous: number | null | undefined }) {
  if (previous == null) return null
  const diff = current - previous
  if (diff === 0) {
    return <Typography variant="caption" component="p" sx={{ fontWeight: 600, color: UI.inkFaint }}>±0</Typography>
  }
  const up = diff > 0
  return (
    <Typography variant="caption" component="p" sx={{ fontWeight: 700, color: up ? UI.successInk : UI.errorInk }}>
      {up ? '▲' : '▼'}{Math.abs(diff)}
    </Typography>
  )
}

function formatPreviousDate(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '前回'
  return formatDate(d, { year: 'numeric', month: 'numeric', day: 'numeric' })
}

type ScoreKey = 'specificity_score' | 'star_score' | 'company_fit_score' | 'length_balance_score'

const SCORE_ITEMS: { key: ScoreKey; label: string; color: string }[] = [
  { key: 'specificity_score',    label: '具体性',       color: 'primary.dark' },
  { key: 'star_score',           label: 'STAR法準拠',   color: UI.violetInk },
  { key: 'company_fit_score',    label: '企業適合性',   color: UI.mark },
  { key: 'length_balance_score', label: '文字数バランス', color: UI.successInk },
]

// 企業適合性以外の項目。null なら「測定できませんでした」（SOCAIAGENT-662）
const UNMEASURED_KEYS: ScoreKey[] = ['specificity_score', 'star_score', 'length_balance_score']

// 添削スコア（前回との差分・企業適合性を評価できなかった理由の案内を含む）
export default function ReviewScoreCard({
  reviewResult,
  reviewedCompany,
}: {
  reviewResult: ReviewResult
  reviewedCompany: string
}) {
  const hasUnmeasured = UNMEASURED_KEYS.some((key) => reviewResult[key] == null)
  return (
    <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `2px solid ${UI.mark}`, bgcolor: `color-mix(in srgb, ${UI.mark} 2%, transparent)` }}>
      <Typography variant="h6" component="p" sx={{ fontWeight: 700, color: UI.mark, mb: reviewResult.previous ? 1 : 2.5 }}>添削スコア</Typography>
      {reviewResult.previous && (
        <Typography variant="caption" component="p" sx={{ color: UI.inkFaint, mb: 2 }}>
          同じ設問の前回（{formatPreviousDate(reviewResult.previous.created_at)}）と比べています
        </Typography>
      )}
      <Stack spacing={2}>
        {SCORE_ITEMS.map(({ key, label, color }) => {
          const score = reviewResult[key]
          if (score == null) {
            // 企業適合性の未評価（企業情報なし）は行ごと出さない。空のバーは 0/10 に見え、
            // 「低く評価された」と誤解させるため(#1524)。理由はスコアの下でまとめて案内する。
            if (key === 'company_fit_score') return null
            // ほかの項目の null は AI の採点を数値にできなかった（SOCAIAGENT-662）。
            // バーも差分も出さず、測れなかったことだけを示す（undefined も同じ扱い）
            return (
              <Box key={key} data-testid={`score-unmeasured-${key}`}>
                <Stack direction="row" justifyContent="space-between">
                  <Typography variant="caption" component="p" sx={{ fontWeight: 600, color: UI.inkSoft }}>{label}</Typography>
                  <Typography variant="caption" component="p" sx={{ fontWeight: 600, color: UI.inkFaint }}>測定できませんでした</Typography>
                </Stack>
              </Box>
            )
          }
          const pct = (score / 10) * 100
          return (
            <Box key={key}>
              <Stack direction="row" justifyContent="space-between" sx={{ mb: 0.5 }}>
                <Typography variant="caption" component="p" sx={{ fontWeight: 600, color: UI.inkSoft }}>{label}</Typography>
                <Stack direction="row" spacing={1} alignItems="baseline">
                  <ScoreDelta current={score} previous={reviewResult.previous?.[key] ?? null} />
                  <Typography variant="caption" component="p" sx={{ fontWeight: 700, color }}>{score} / 10</Typography>
                </Stack>
              </Stack>
              <LinearProgress
                variant="determinate"
                value={pct}
                sx={{ height: 8, borderRadius: 4, bgcolor: UI.ruleSoft, '& .MuiLinearProgress-bar': { bgcolor: color, borderRadius: 4 } }}
              />
            </Box>
          )
        })}
      </Stack>
      {hasUnmeasured && (
        <Typography variant="body1" role="status" sx={{ mt: 2, color: UI.inkFaint, lineHeight: 1.8 }}>
          一部の項目は今回うまく採点できませんでした。フィードバックと改善文は利用できます。点数が揃わなかったため、今回の結果は履歴に残らず、前回との差分にも反映されません。点数も知りたい場合は、文章を少し直してからもう一度添削してください。
        </Typography>
      )}
      {reviewResult.company_fit_score == null && (
        !reviewedCompany ? (
          <Typography variant="body1" sx={{ mt: 2, color: UI.inkFaint, lineHeight: 1.8 }}>
            企業名を入力して添削すると、企業適合性も評価します。
          </Typography>
        ) : (
          // 「企業情報を取得できたか」は company_fit_score ではなく company_context_source で判断する。
          // 取得できていてもスコアだけ算出できないことがあり（企業情報を根拠にした対策アドバイスは
          // 出ている）、そこで「公開情報が見つかりませんでした」と出すと画面が矛盾する(#1524)。
          <Alert
            severity="info"
            role="status"
            sx={{ typography: 'body1', mt: 2, borderRadius: 2 }}
          >
            <Typography variant="subtitle1" component="h3" sx={{ fontWeight: 700, mb: 0.5 }}>
              {(reviewResult.company_context_source ?? 'none') === 'none'
                ? '企業情報を取得できなかったため、企業適合性は評価していません'
                : '今回は企業適合性の点数を算出できませんでした'}
            </Typography>
            <Typography variant="body1" sx={{ lineHeight: 1.8 }}>
              {(reviewResult.company_context_source ?? 'none') === 'none'
                ? `「${reviewedCompany}」の公開情報が見つかりませんでした。根拠のない点数は出さないようにしています。${hasUnmeasured ? '' : '上の項目とフィードバックは通常どおり評価済みです。'}企業名を正式名称（例: 株式会社◯◯）で入力し直すと、企業適合性も評価できる場合があります。`
                : `「${reviewedCompany}」の情報は参照できましたが、点数としてまとめられませんでした。${hasUnmeasured ? 'フィードバックと企業ごとの対策アドバイスは利用できます。' : '上の項目とフィードバック、企業ごとの対策アドバイスは通常どおり利用できます。'}点数も知りたい場合は、もう一度「添削する」を押してください。`}
            </Typography>
          </Alert>
        )
      )}
    </Paper>
  )
}

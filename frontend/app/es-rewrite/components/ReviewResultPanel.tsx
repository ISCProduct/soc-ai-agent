import { Box, Button, Chip, CircularProgress, Divider, IconButton, Paper, Stack, Tooltip, Typography } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import ContentCopyIcon from '@mui/icons-material/ContentCopy'
import CheckIcon from '@mui/icons-material/Check'
import FormatFindingsSection from '@/components/feedback/FormatFindingsSection'
import { UI } from '@/lib/design/tokens'
import type { createTextDiff } from '../text-diff'
import type { AnchoredFeedbackItem, ReviewFeedbackItem, ReviewResult } from '../types'
import CharCountNote from './CharCountNote'
import HighlightedDiffText, { DIFF_HIGHLIGHT_SX } from './HighlightedDiffText'
import ReviewScoreCard from './ReviewScoreCard'

const FEEDBACK_SCORE_LABELS: Record<ReviewFeedbackItem['score_key'], string> = {
  specificity_score: '具体性',
  star_score: 'STAR法準拠',
  company_fit_score: '企業適合性',
  length_balance_score: '文字数バランス',
}

type Props = {
  reviewResult: ReviewResult
  // 添削に使った原文・企業名・字数上限。入力欄はあとから編集できるため結果と一緒に受け取る
  reviewedOriginalText: string
  reviewedCompany: string
  requestedCharLimit: number | null
  // 差分と指摘アンカーは呼び出し側で useMemo する（HighlightedDiffText の memo を効かせるため）
  reviewDiff: ReturnType<typeof createTextDiff> | null
  anchoredFeedback: AnchoredFeedbackItem[]
  copied: boolean
  onCopy: (text: string) => void
  improveLoading?: boolean
  improveError?: string | null
}

// ES添削の結果（スコア・形式チェック・フィードバック・企業別アドバイス・改善前後の差分）
export default function ReviewResultPanel({
  reviewResult,
  reviewedOriginalText,
  reviewedCompany,
  requestedCharLimit,
  reviewDiff,
  anchoredFeedback,
  copied,
  onCopy,
  improveLoading = false,
  improveError = null,
}: Props) {
  const showComparison = Boolean(reviewResult.improved_text) || reviewResult.improved_length_satisfied === false
  return (
    <Stack spacing={2}>
      {/* Score gauges */}
        <ReviewScoreCard reviewResult={reviewResult} reviewedCompany={reviewedCompany} />

      {/* Feedback */}
      {reviewResult.format_findings && (
        <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid ${UI.ruleSoft}`, bgcolor: UI.field }}>
          <FormatFindingsSection findings={reviewResult.format_findings} text={reviewedOriginalText} />
        </Paper>
      )}

      <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid ${UI.ruleSoft}`, bgcolor: UI.field }}>
        <Typography variant="h6" component="p" sx={{ fontWeight: 700, mb: 1.5 }}>フィードバック</Typography>
        <Typography variant="body2" sx={{ color: UI.inkSoft, lineHeight: 1.8 }}>
          {reviewResult.feedback}
        </Typography>
        {anchoredFeedback.length > 0 && (
          <Box sx={{ mt: 2 }}>
            <Typography variant="subtitle1" component="p" sx={{ fontWeight: 700, mb: 1 }}>
              指摘と改善のヒント
            </Typography>
            <Stack spacing={1.5}>
              {anchoredFeedback.map(item => (
                <Box
                  key={item.index}
                  sx={{ borderLeft: `3px solid ${UI.mark}`, pl: 1.5, py: 0.25 }}
                >
                  <Typography variant="caption" component="p" sx={{ fontWeight: 700, color: UI.mark, mb: 0.5 }}>
                    {FEEDBACK_SCORE_LABELS[item.score_key]}
                  </Typography>
                  <Typography variant="body2" sx={{ color: UI.ink, lineHeight: 1.7 }}>
                    {item.issue}
                  </Typography>
                  <Typography
                    variant="body1" component="blockquote"
                    sx={{
                      m: 0,
                      mt: 0.75,
                      pl: 1,
                      borderLeft: `2px solid ${UI.ruleSoft}`,
                      color: UI.inkFaint,
                    }}
                  >
                    「{item.source_excerpt}」
                  </Typography>
                  <Typography variant="body2" sx={{ color: UI.inkSoft, lineHeight: 1.7, mt: 0.5 }}>
                    改善のヒント：{item.suggestion}
                  </Typography>
                  <Button
                    component="a"
                    href={`#${item.anchorId}`}
                    size="small"
                    onClick={() => document.getElementById(item.anchorId)?.focus({ preventScroll: true })}
                    sx={{ mt: 0.5, px: 0, minWidth: 0, textTransform: 'none' }}
                  >
                    原文の該当箇所を見る
                  </Button>
                </Box>
              ))}
            </Stack>
          </Box>
        )}
      </Paper>

      {reviewResult.company_strategy && (
        <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid ${UI.tint}`, bgcolor: UI.field }}>
          <Typography variant="h6" component="p" sx={{ fontWeight: 700, mb: 1.5 }}>🏢 {reviewedCompany || '志望企業'}への対策アドバイス</Typography>
          <Typography variant="body2" sx={{ color: UI.inkSoft, lineHeight: 1.8, whiteSpace: 'pre-wrap' }}>{reviewResult.company_strategy}</Typography>
        </Paper>
      )}

      {improveError && (
        <Alert severity="warning" role="status">
          {improveError}
        </Alert>
      )}

      {improveLoading && !reviewResult.improved_text && !improveError && (
        <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid ${UI.ruleSoft}`, bgcolor: UI.field }}>
          <Stack direction="row" spacing={1.5} alignItems="center" role="status" aria-live="polite">
            <CircularProgress size={20} aria-hidden />
            <Typography variant="body2" sx={{ color: UI.inkSoft }}>
              改善文を作成しています…
            </Typography>
          </Stack>
        </Paper>
      )}

      {/* 改善文がまだ無い（評価だけ・改善文の失敗）ときも、指摘のリンク先になる原文は出す */}
      {!showComparison && anchoredFeedback.length > 0 && (
        <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid ${UI.ruleSoft}`, bgcolor: UI.field }}>
          <Typography variant="caption" component="p" sx={{ fontWeight: 700, mb: 1, color: UI.inkFaint }}>
            元の文章
          </Typography>
          <HighlightedDiffText
            segments={[{ text: reviewedOriginalText, kind: 'unchanged', start: 0, end: reviewedOriginalText.length }]}
            anchors={anchoredFeedback}
            ariaLabel="指摘箇所を示した元の文章"
          />
        </Paper>
      )}

      {/* Before / After comparison */}
      {showComparison && (
        <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid ${UI.ruleSoft}`, bgcolor: UI.field }}>
          <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', mb: 2 }}>
            <Typography variant="h6" component="p" sx={{ fontWeight: 700 }}>改善後テキスト</Typography>
            {reviewResult.improved_text && (
              <Tooltip title={copied ? 'コピーしました' : 'クリップボードにコピー'}>
                <IconButton
                  size="small"
                  onClick={() => onCopy(reviewResult.improved_text)}
                  aria-label="改善文をコピー"
                  sx={{
                    bgcolor: copied ? 'success.main' : UI.tint,
                    color: copied ? 'success.contrastText' : UI.inkSoft,
                    '&:hover': { bgcolor: copied ? 'success.dark' : UI.ruleSoft },
                  }}
                >
                  {copied
                    ? <CheckIcon sx={{ width: 18, height: 18 }} />
                    : <ContentCopyIcon sx={{ fontSize: 18 }} />
                  }
                </IconButton>
              </Tooltip>
            )}
          </Box>
          <Stack direction="row" spacing={1} sx={{ mb: 1.5, flexWrap: 'wrap' }}>
            <Chip size="small" label="追加" sx={{ ...DIFF_HIGHLIGHT_SX.added, '& .MuiChip-label': { textDecoration: 'inherit' } }} />
            <Chip size="small" label="削除" sx={{ ...DIFF_HIGHLIGHT_SX.removed, '& .MuiChip-label': { textDecoration: 'inherit' } }} />
          </Stack>
          {reviewDiff?.usedFallback && (
            <Alert severity="warning" role="status" sx={{ mb: 1.5 }}>
              文章が長いため差分を簡易表示しています。変更箇所を正確に示していない場合があります。
            </Alert>
          )}
          {reviewDiff &&
            !reviewDiff.original.some(segment => segment.kind === 'removed') &&
            !reviewDiff.improved.some(segment => segment.kind === 'added') && (
              <Alert severity="info" role="status" sx={{ mb: 1.5 }}>
                改善前後に差分はありませんでした。
              </Alert>
            )}
          <Typography variant="caption" component="p" sx={{ fontWeight: 700, color: UI.inkFaint, mb: 0.5 }}>
            改善後（追加をハイライト）
          </Typography>
          {reviewDiff && (
            <HighlightedDiffText
              segments={reviewDiff.improved}
              ariaLabel="追加箇所を示した改善後テキスト"
            />
          )}
          <CharCountNote result={reviewResult} charLimit={requestedCharLimit} />
          <Divider sx={{ my: 2 }} />
          <Typography variant="caption" component="p" sx={{ fontWeight: 700, mb: 1, color: UI.inkFaint }}>
            元の文章（削除をハイライト）
          </Typography>
          {reviewDiff && (
            <HighlightedDiffText
              segments={reviewDiff.original}
              anchors={anchoredFeedback}
              ariaLabel="削除箇所と指摘箇所を示した元の文章"
            />
          )}
        </Paper>
      )}
    </Stack>
  )
}

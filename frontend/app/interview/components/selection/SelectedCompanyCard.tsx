import { Box, Button, Chip, Paper, Stack, Typography } from '@mui/material'
import ApartmentIcon from '@mui/icons-material/Apartment'
import ArrowForwardIcon from '@mui/icons-material/ArrowForward'
import LightbulbIcon from '@mui/icons-material/Lightbulb'
import { ErrorState } from '@/components/common/ErrorState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { UI } from '@/lib/design/tokens'
import { useStudentTheme } from '@/components/providers/MuiProvider'
import { SELECTION_COLORS } from '../../callTokens'
import { interviewLimits } from '@/lib/interview'
import { withStableKeys } from '@/lib/list-keys'
import { INTERVIEW_STAGES } from '../../interviewStage'
import type { SelectionScreenProps } from './types'

type Props = Required<Pick<SelectionScreenProps,
  | 'interviewCompany'
  | 'selectedPosition'
  | 'interviewStage'
  | 'questionDurationSeconds'
  | 'companyHints'
  | 'hintsLoading'
  | 'hintsError'
  | 'onStartInterview'
>> & Pick<SelectionScreenProps, 'onRetryHints'>

export default function SelectedCompanyCard({
  interviewCompany,
  selectedPosition,
  interviewStage,
  questionDurationSeconds,
  companyHints,
  hintsLoading,
  hintsError,
  onRetryHints,
  onStartInterview,
}: Props) {
  const { mode } = useStudentTheme()
  const colors = SELECTION_COLORS[mode]

  return (
    <Box sx={{ position: { md: 'sticky' }, top: 32, display: 'flex', flexDirection: 'column', gap: 3 }}>
      <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid color-mix(in srgb, ${UI.mark} 19%, transparent)`, bgcolor: `color-mix(in srgb, ${UI.mark} 2%, transparent)` }}>
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mb: 3 }}>
          <Box sx={{ width: 48, height: 48, borderRadius: 2, bgcolor: UI.field, border: `1px solid ${UI.ruleSoft}`, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
            <ApartmentIcon sx={{ color: UI.mark }} />
          </Box>
          <Box>
            <Typography sx={{ fontWeight: 700, fontSize: 15 }}>{interviewCompany?.name || '企業未選択'}</Typography>
            <Typography sx={{ fontSize: 13, color: UI.inkFaint }}>{interviewCompany?.industry || '業種未設定'}</Typography>
          </Box>
        </Box>

        <Stack spacing={2.5}>
          <Box>
            <Typography sx={{ fontSize: 11, fontWeight: 700, color: UI.inkFaint, textTransform: 'uppercase', letterSpacing: 1, mb: 0.5 }}>応募ポジション</Typography>
            <Typography sx={{ fontWeight: 600, fontSize: 15 }}>{selectedPosition.title}</Typography>
          </Box>
          <Box>
            <Typography sx={{ fontSize: 11, fontWeight: 700, color: UI.inkFaint, textTransform: 'uppercase', letterSpacing: 1, mb: 0.5 }}>面接の段階</Typography>
            <Typography sx={{ fontWeight: 600, fontSize: 15 }}>
              {INTERVIEW_STAGES.find((s) => s.id === interviewStage)?.label ?? '指定しない'}
            </Typography>
          </Box>
          <Box>
            <Typography sx={{ fontSize: 11, fontWeight: 700, color: UI.inkFaint, textTransform: 'uppercase', letterSpacing: 1, mb: 0.5 }}>企業概要</Typography>
            <Typography sx={{ fontSize: 13, color: UI.inkFaint, lineHeight: 1.7 }}>
              {interviewCompany?.description
                ? interviewCompany.description.slice(0, 120) + (interviewCompany.description.length > 120 ? '...' : '')
                : '企業を選択すると詳細が表示されます。'}
            </Typography>
          </Box>
          <Box sx={{ pt: 2, borderTop: `1px solid color-mix(in srgb, ${UI.mark} 8%, transparent)` }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1 }}>
              <Typography sx={{ fontSize: 14 }}>⏱</Typography>
              <Typography sx={{ fontSize: 13, color: UI.inkSoft }}>所要時間: {interviewLimits.maxMinutes}分</Typography>
            </Box>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
              <Typography sx={{ fontSize: 14 }}>❓</Typography>
              <Typography sx={{ fontSize: 13, color: UI.inkSoft }}>
                {selectedPosition.questions}問（1問あたり約{Math.round(questionDurationSeconds / 60)}分）
              </Typography>
            </Box>
          </Box>
        </Stack>
      </Paper>

      {/* 企業別面接傾向ヒント */}
      {interviewCompany && (
        <Paper elevation={0} sx={{ p: 2.5, borderRadius: 2, border: '1px solid', borderColor: colors.hintsBorder, bgcolor: colors.hintsBg }}>
          <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1.5 }}>
            <LightbulbIcon sx={{ fontSize: 18, color: colors.hintsIcon }} />
            <Typography sx={{ fontWeight: 700, fontSize: 14, color: colors.hintsTitle }}>
              {interviewCompany.name} の面接傾向
            </Typography>
          </Box>
          {interviewCompany.provisional ? (
            // 企業名の入力中はヒントを読みに行かない（SOCAIAGENT-1030）。「まだありません」と誤解させない
            <Typography sx={{ fontSize: 12, color: '#92400e' }}>
              企業名が確定すると、面接傾向を表示します。
            </Typography>
          ) : hintsLoading ? (
            <ListSkeleton rows={2} rowHeight={56} label="企業情報を読み込み中..." />
          ) : hintsError ? (
            <ErrorState
              title="面接傾向を取得できませんでした。"
              description={`面接は開始できます。${hintsError}`}
              onRetry={onRetryHints}
            />
          ) : companyHints && (companyHints.style_tags.length > 0 || companyHints.top_questions.length > 0 || companyHints.company_brief) ? (
            <Stack spacing={1.5}>
              {companyHints.company_brief ? (
                <Box>
                  <Typography sx={{ fontSize: 11, fontWeight: 700, color: colors.hintsLabel, mb: 0.5 }}>企業スナップショット（DB）</Typography>
                  <Typography sx={{ fontSize: 12, color: colors.hintsBody, whiteSpace: 'pre-wrap', lineHeight: 1.5 }}>
                    {companyHints.company_brief}
                  </Typography>
                </Box>
              ) : null}
              {companyHints.style_tags.length > 0 && (
                <Box>
                  <Typography sx={{ fontSize: 11, fontWeight: 700, color: colors.hintsLabel, mb: 0.5 }}>面接スタイル</Typography>
                  <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 0.5 }}>
                    {withStableKeys(companyHints.style_tags).map(({ key, item: tag }) => (
                      <Chip key={key} label={tag} size="small" sx={{ bgcolor: colors.hintsTag, color: colors.hintsTitle, fontWeight: 600, fontSize: 11, border: '1px solid', borderColor: colors.hintsBorder }} />
                    ))}
                  </Box>
                </Box>
              )}
              {companyHints.top_questions.length > 0 && (
                <Box>
                  <Typography sx={{ fontSize: 11, fontWeight: 700, color: colors.hintsLabel, mb: 0.5 }}>よく聞かれる質問</Typography>
                  <Stack spacing={0.5}>
                    {withStableKeys(companyHints.top_questions).map(({ key, item: q, index: i }) => (
                      <Box key={key} sx={{ display: 'flex', gap: 1, alignItems: 'flex-start' }}>
                        <Typography sx={{ fontSize: 11, fontWeight: 700, color: UI.mark, minWidth: 16 }}>{i + 1}.</Typography>
                        <Typography sx={{ fontSize: 12, color: colors.hintsBody, lineHeight: 1.5 }}>{q}</Typography>
                      </Box>
                    ))}
                  </Stack>
                </Box>
              )}
            </Stack>
          ) : (
            <Typography sx={{ fontSize: 12, color: colors.hintsTitle }}>
              この企業の面接傾向はまだありません。面接を始めると、管理者に情報の取得を依頼します。
            </Typography>
          )}
        </Paper>
      )}

      <Button
        variant="contained"
        fullWidth
        endIcon={<ArrowForwardIcon />}
        // ヒントは付加情報なので、取得を待たずに開始できる（取得できていなければ標準の質問で進む）
        disabled={!interviewCompany}
        onClick={onStartInterview}
        sx={{
          bgcolor: UI.mark, '&:hover': { bgcolor: `color-mix(in srgb, ${UI.mark} 88%, transparent)` },
          borderRadius: 2, py: 1.8, fontWeight: 700, fontSize: 16,
          textTransform: 'none',
          boxShadow: `0 8px 24px color-mix(in srgb, ${UI.mark} 19%, transparent)`,
          '&:disabled': { bgcolor: UI.ruleSoft, color: UI.inkFaint, boxShadow: 'none' },
        }}
      >
        面接を開始する
      </Button>
      <Typography sx={{ fontSize: 12, textAlign: 'center', color: UI.inkFaint }}>
        開始すると利用規約に同意したことになります
      </Typography>
    </Box>
  )
}

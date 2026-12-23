'use client'

import { useId } from 'react'
import { Box, Button, Paper, Stack, Typography } from '@mui/material'
import { statusLabel, type ApplicationListItem } from '@/lib/company/applications'
import {
  MEETING_PROVIDER_LABELS,
  SELECTION_STAGES,
  SELECTION_STAGE_LABELS,
  canRejectStage,
  formatInterviewAt,
  isOpenApplicationStatus,
  isResultUndisclosed,
  nextSelectionStage,
  toSelectionStage,
  type SelectionStage,
} from '@/lib/selection-interview'

function studentLabel(item: ApplicationListItem): string {
  return item.student_name || '非公開の学生'
}

/** 今後の面接のうち一番近いもの。無ければ最後に設定したもの。 */
function nextInterview(item: ApplicationListItem) {
  const list = item.interviews ?? []
  const now = Date.now()
  return list.find((iv) => new Date(iv.scheduled_at).getTime() >= now) ?? list[list.length - 1]
}

function StageColumn({
  stage,
  items,
  isOwner,
  busyId,
  onMove,
  onReject,
  onSchedule,
  onAutoSchedule,
}: {
  stage: SelectionStage
  items: ApplicationListItem[]
  isOwner: boolean
  busyId: number | null
  onMove: (item: ApplicationListItem, next: SelectionStage) => void
  onReject: (item: ApplicationListItem) => void
  onSchedule: (item: ApplicationListItem) => void
  onAutoSchedule?: (item: ApplicationListItem) => void
}) {
  const headingId = useId()
  return (
    <Paper
      component="section"
      aria-labelledby={headingId}
      sx={{
        border: '1px solid',
        borderColor: 'divider',
        p: 1.5,
        minWidth: { md: 220 },
        flex: { md: '1 0 220px' },
        bgcolor: 'background.default',
      }}
    >
      <Typography id={headingId} variant="h6" component="h2" sx={{ mb: 1 }}>
        {SELECTION_STAGE_LABELS[stage]}
        <Typography component="span" variant="body2" color="text.secondary" sx={{ ml: 1 }}>
          {items.length}件
        </Typography>
      </Typography>
      {items.length === 0 ? (
        <Typography variant="body2" color="text.secondary">
          この段階の応募はありません
        </Typography>
      ) : (
        <Stack spacing={1} component="ul" sx={{ listStyle: 'none', m: 0, p: 0 }}>
          {items.map((item) => {
            const name = studentLabel(item)
            const next = nextSelectionStage(stage)
            const iv = nextInterview(item)
            const busy = busyId === item.id
            const open = isOpenApplicationStatus(item.status)
            return (
              <Paper component="li" key={item.id} sx={{ border: '1px solid', borderColor: 'divider', p: 1.5 }}>
                <Typography variant="body1" fontWeight={700}>
                  {name}
                </Typography>
                {iv ? (
                  <Typography variant="caption" component="p" color="text.secondary">
                    {SELECTION_STAGE_LABELS[iv.stage]}：{formatInterviewAt(iv.scheduled_at)}（
                    {MEETING_PROVIDER_LABELS[iv.meeting_provider]}）
                  </Typography>
                ) : (
                  stage !== 'screening' &&
                  stage !== 'offer' &&
                  stage !== 'rejected' && (
                    <Typography variant="caption" component="p" color="text.secondary">
                      面接は未設定です
                    </Typography>
                  )
                )}
                {!open && (
                  <Typography variant="caption" component="p" color="text.secondary">
                    選考終了（{statusLabel(item.status)}）
                  </Typography>
                )}
                {item.status === 'rejected' && isResultUndisclosed(item.result_disclose_at, new Date()) && (
                  <Typography variant="caption" component="p" color="text.secondary">
                    学生への公開：{formatInterviewAt(item.result_disclose_at ?? '')}
                  </Typography>
                )}
                {isOwner && open && (next || canRejectStage(stage)) && (
                  <Stack direction="row" flexWrap="wrap" gap={1} sx={{ mt: 1 }}>
                    {next && (
                      <Button
                        variant="contained"
                        disabled={busy}
                        onClick={() => onMove(item, next)}
                        aria-label={`${name}を${SELECTION_STAGE_LABELS[next]}へ進める`}
                      >
                        {SELECTION_STAGE_LABELS[next]}へ
                      </Button>
                    )}
                    {canRejectStage(stage) && (
                      <Button
                        variant="outlined"
                        color="error"
                        disabled={busy}
                        onClick={() => onReject(item)}
                        aria-label={`${name}を不合格にする`}
                      >
                        不合格
                      </Button>
                    )}
                    {canRejectStage(stage) && (
                      <Button
                        variant="outlined"
                        disabled={busy}
                        onClick={() => onSchedule(item)}
                        aria-label={`${name}の面接を設定する`}
                      >
                        面接を設定
                      </Button>
                    )}
                    {canRejectStage(stage) && onAutoSchedule && (
                      <Button
                        variant="outlined"
                        disabled={busy}
                        onClick={() => onAutoSchedule(item)}
                        aria-label={`${name}の面接の日程をカレンダーから調整する`}
                      >
                        日程を調整
                      </Button>
                    )}
                  </Stack>
                )}
              </Paper>
            )
          })}
        </Stack>
      )}
    </Paper>
  )
}

/**
 * 本選考の選考ボード（SOCAIAGENT-911）。表示中のページの応募を選考ステップの列に並べる。
 * 段階は文字の見出しで示し、色だけに頼らない。
 */
export function SelectionBoard(props: {
  items: ApplicationListItem[]
  isOwner: boolean
  busyId: number | null
  onMove: (item: ApplicationListItem, next: SelectionStage) => void
  onReject: (item: ApplicationListItem) => void
  onSchedule: (item: ApplicationListItem) => void
  /** 面接官のカレンダーの空き時間から日程を調整する（SOCAIAGENT-923）。渡したときだけボタンを出す */
  onAutoSchedule?: (item: ApplicationListItem) => void
}) {
  const grouped = new Map<SelectionStage, ApplicationListItem[]>(SELECTION_STAGES.map((s) => [s, []]))
  for (const item of props.items) {
    grouped.get(toSelectionStage(item.selection_stage))?.push(item)
  }
  return (
    <Box
      sx={{
        display: 'flex',
        flexDirection: { xs: 'column', md: 'row' },
        gap: 1.5,
        overflowX: { md: 'auto' },
        pb: 1,
      }}
    >
      {SELECTION_STAGES.map((stage) => (
        <StageColumn
          key={stage}
          stage={stage}
          items={grouped.get(stage) ?? []}
          isOwner={props.isOwner}
          busyId={props.busyId}
          onMove={props.onMove}
          onReject={props.onReject}
          onSchedule={props.onSchedule}
          onAutoSchedule={props.onAutoSchedule}
        />
      ))}
    </Box>
  )
}

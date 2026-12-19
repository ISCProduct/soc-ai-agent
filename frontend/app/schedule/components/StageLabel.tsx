import { Chip } from '@mui/material'
import { SCHEDULE_STAGE_TEXT } from '@/lib/student-theme'
import { stageColor } from '../schedule-stage'

/** 選考段階のラベル。長い段階名でも折り返して幅に収める */
export function StageLabel({ stage }: { stage: string }) {
  return (
    <Chip label={stage} size="small" sx={{
      bgcolor: stageColor(stage), color: SCHEDULE_STAGE_TEXT, height: 'auto', minHeight: 24,
      maxWidth: '100%', fontSize: '0.875rem',
      '& .MuiChip-label': { whiteSpace: 'normal', overflowWrap: 'anywhere', py: 0.25 },
    }} />
  )
}

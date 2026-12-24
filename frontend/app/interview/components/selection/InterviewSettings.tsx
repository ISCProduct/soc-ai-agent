import { Box, Button, FormControlLabel, Paper, Radio, RadioGroup, Typography } from '@mui/material'
import CheckCircleIcon from '@mui/icons-material/CheckCircle'
import { Alert } from '@/components/common/Alert'
import { focusRingSx, UI } from '@/lib/design/tokens'
import { POSITIONS } from '../../constants'
import { INTERVIEW_STAGES, toCompanyPosition } from '../../interviewStage'
import { activateOnEnterOrSpace, arrowKeyTarget, focusSiblingByRole } from './selectionKeyboard'
import type { SelectionScreenProps } from './types'

type Props = Required<Pick<SelectionScreenProps,
  | 'positionCategory'
  | 'setPositionCategory'
  | 'selectedPosition'
  | 'setSelectedPosition'
  | 'companyPositions'
  | 'companyPositionsError'
  | 'onRetryCompanyPositions'
  | 'interviewStage'
  | 'setInterviewStage'
  | 'scheduleError'
  | 'onRetrySchedule'
>>

export default function InterviewSettings({
  positionCategory,
  setPositionCategory,
  selectedPosition,
  setSelectedPosition,
  companyPositions,
  companyPositionsError,
  onRetryCompanyPositions,
  interviewStage,
  setInterviewStage,
  scheduleError,
  onRetrySchedule,
}: Props) {
  return (
    <>
      <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid ${UI.ruleSoft}` }}>
        <Typography sx={{ fontWeight: 700, fontSize: 17, mb: 2 }}>応募職種</Typography>

        {companyPositionsError && (
          <Alert
            severity="warning"
            role="alert"
            sx={{ mb: 2 }}
            action={<Button color="inherit" size="small" onClick={onRetryCompanyPositions}>再試行</Button>}
          >
            この企業の募集職種を読み込めませんでした。下の一覧から選んで練習できます。
          </Alert>
        )}

        {companyPositions.length > 0 && (
          <Box sx={{ mb: 2.5 }}>
            <Typography id="company-positions-label" sx={{ fontWeight: 700, fontSize: 13, color: UI.inkSoft, mb: 0.5 }}>
              この企業の募集職種
            </Typography>
            <RadioGroup
              aria-labelledby="company-positions-label"
              value={selectedPosition.id}
              onChange={(e) => {
                const job = companyPositions.find((p) => `job-${p.id}` === e.target.value)
                if (job) setSelectedPosition(toCompanyPosition(job, positionCategory))
              }}
            >
              {companyPositions.map((job) => (
                <FormControlLabel key={job.id} value={`job-${job.id}`} control={<Radio size="small" />} label={job.title} />
              ))}
            </RadioGroup>
            <Typography sx={{ fontSize: 12, color: UI.inkFaint, mt: 1 }}>
              下の一覧からも選べます。
            </Typography>
          </Box>
        )}

        {/* Category tab */}
        <Box sx={{ display: 'flex', gap: 1, mb: 2 }}>
          <Button
            size="small"
            onClick={() => {
              setPositionCategory('general')
              if (selectedPosition.category === 'sier') setSelectedPosition(POSITIONS[0])
            }}
            sx={{
              px: 2, py: 0.6, borderRadius: 2, textTransform: 'none', fontWeight: 600, fontSize: 13,
              bgcolor: positionCategory === 'general' ? UI.mark : UI.tint,
              color: positionCategory === 'general' ? UI.field : UI.inkSoft,
              '&:hover': { bgcolor: positionCategory === 'general' ? `color-mix(in srgb, ${UI.mark} 88%, transparent)` : UI.ruleSoft },
            }}
          >
            💼 一般・IT職種
          </Button>
          <Button
            size="small"
            onClick={() => {
              setPositionCategory('sier')
              if (selectedPosition.category === 'general') {
                const firstSier = POSITIONS.find((p) => p.category === 'sier')
                if (firstSier) setSelectedPosition(firstSier)
              }
            }}
            sx={{
              px: 2, py: 0.6, borderRadius: 2, textTransform: 'none', fontWeight: 600, fontSize: 13,
              bgcolor: positionCategory === 'sier' ? UI.mark : UI.tint,
              color: positionCategory === 'sier' ? UI.field : UI.inkSoft,
              '&:hover': { bgcolor: positionCategory === 'sier' ? `color-mix(in srgb, ${UI.mark} 88%, transparent)` : UI.ruleSoft },
            }}
          >
            🏗️ SIer職種
          </Button>
        </Box>

        <Box
          role="radiogroup"
          aria-label="応募職種"
          sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr' }, gap: 1.5 }}
        >
          {POSITIONS.filter(p => p.category === positionCategory).map((pos, posIndex, categoryPositions) => {
            const isSelected = selectedPosition.id === pos.id
            // Tab で入るのは選んでいる職種だけ。選んでいる職種がこの分類に無ければ先頭（#2215）
            const hasSelectedInCategory = categoryPositions.some((p) => p.id === selectedPosition.id)
            const isTabStop = isSelected || (!hasSelectedInCategory && posIndex === 0)
            return (
              <Box
                key={pos.id}
                role="radio"
                aria-checked={isSelected}
                tabIndex={isTabStop ? 0 : -1}
                onClick={() => setSelectedPosition(pos)}
                onKeyDown={(e) => {
                  // 矢印キー・Home・End で次の職種へ移り、そのまま選ぶ（#2215）
                  const next = arrowKeyTarget(e.key, posIndex, categoryPositions.length)
                  if (next !== null) {
                    e.preventDefault()
                    setSelectedPosition(categoryPositions[next])
                    focusSiblingByRole(e, 'radio', next)
                    return
                  }
                  activateOnEnterOrSpace(e, () => setSelectedPosition(pos))
                }}
                sx={{
                  position: 'relative', display: 'flex', alignItems: 'center', gap: 1.5,
                  p: 2, borderRadius: 2, cursor: 'pointer',
                  border: `2px solid ${isSelected ? UI.mark : 'transparent'}`,
                  bgcolor: isSelected ? `color-mix(in srgb, ${UI.mark} 3%, transparent)` : UI.tint,
                  transition: 'border-color 0.15s, background-color 0.15s',
                  '&:hover': { borderColor: isSelected ? UI.mark : UI.rule },
                  '&:focus-visible': focusRingSx(),
                }}
              >
                <Typography sx={{ fontSize: 22 }}>{pos.icon}</Typography>
                <Box sx={{ flex: 1 }}>
                  <Typography sx={{ fontWeight: 700, fontSize: 14, color: UI.ink }}>{pos.title}</Typography>
                  <Typography sx={{ fontSize: 12, color: UI.inkFaint }}>{pos.department}</Typography>
                </Box>
                <Box sx={{ position: 'absolute', right: 12, top: '50%', transform: 'translateY(-50%)' }}>
                  {isSelected
                    ? <CheckCircleIcon sx={{ color: UI.mark, fontSize: 20 }} />
                    : <Box sx={{ width: 18, height: 18, borderRadius: '50%', border: `2px solid ${UI.rule}` }} />
                  }
                </Box>
              </Box>
            )
          })}
        </Box>
      </Paper>

      {/* 面接の段階（SOCAIAGENT-853） */}
      <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid ${UI.ruleSoft}` }}>
        <Typography id="interview-stage-label" sx={{ fontWeight: 700, fontSize: 17, mb: 0.5 }}>面接の段階</Typography>
        <Typography sx={{ fontSize: 13, color: UI.inkFaint, mb: 1.5 }}>
          選ぶと、その段階でよく聞かれる内容を重点に練習します。予定に次の面接があれば、その段階を選んであります。
        </Typography>
        {scheduleError && (
          <Alert
            severity="warning"
            role="alert"
            sx={{ mb: 1.5 }}
            action={<Button color="inherit" size="small" onClick={onRetrySchedule}>再試行</Button>}
          >
            予定を読み込めませんでした。段階は手で選べます。
          </Alert>
        )}
        <RadioGroup
          row
          aria-labelledby="interview-stage-label"
          value={interviewStage}
          onChange={(e) => {
            const next = INTERVIEW_STAGES.find((s) => s.id === e.target.value)?.id ?? ''
            setInterviewStage(next)
          }}
        >
          <FormControlLabel value="" control={<Radio size="small" />} label="指定しない" />
          {INTERVIEW_STAGES.map((stage) => (
            <FormControlLabel key={stage.id} value={stage.id} control={<Radio size="small" />} label={stage.label} />
          ))}
        </RadioGroup>
      </Paper>
    </>
  )
}

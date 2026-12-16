import { Box, Checkbox, FormControlLabel, Typography } from '@mui/material'
import { UI } from '@/lib/design/tokens'
import { RESUME_REFERENCE_NOTICE } from '../../resumeNotice'

interface ResumeReferenceCheckProps {
  checked: boolean
  onChange: (checked: boolean) => void
}

/** 履歴書を質問づくりに参照することの表示と、参照しない選択（#2274）。チェックを外すと参照しない。 */
export default function ResumeReferenceCheck({ checked, onChange }: ResumeReferenceCheckProps) {
  return (
    <Box data-testid="resume-reference-notice">
      <FormControlLabel
        sx={{ alignItems: 'flex-start', m: 0 }}
        control={
          <Checkbox
            checked={checked}
            onChange={(e) => onChange(e.target.checked)}
            sx={{ p: 1.25, color: UI.inkSoft, '&.Mui-checked': { color: UI.mark } }}
          />
        }
        label={
          <Box sx={{ pt: 1.25 }}>
            <Typography sx={{ fontSize: 14, fontWeight: 600, color: UI.ink }}>
              登録済みの履歴書を質問づくりに使う
            </Typography>
            <Typography sx={{ fontSize: 12, color: UI.inkSoft, mt: 0.5 }}>
              {RESUME_REFERENCE_NOTICE}チェックを外すと、履歴書を使わずに質問します。
            </Typography>
          </Box>
        }
      />
    </Box>
  )
}

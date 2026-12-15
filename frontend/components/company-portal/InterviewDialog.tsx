'use client'

import { useId, useState } from 'react'
import {
  Alert,
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  FormControlLabel,
  FormLabel,
  InputLabel,
  MenuItem,
  Radio,
  RadioGroup,
  Select,
  Stack,
  TextField,
} from '@mui/material'
import type { CreateInterviewInput } from '@/lib/company/applications'
import {
  INTERVIEW_STAGES,
  MEETING_PROVIDER_LABELS,
  SELECTION_STAGE_LABELS,
  isAllowedMeetingUrl,
  type InterviewStage,
  type MeetingProvider,
} from '@/lib/selection-interview'

const URL_EXAMPLES: Record<MeetingProvider, string> = {
  zoom: 'https://us02web.zoom.us/j/...',
  meet: 'https://meet.google.com/...',
}

/**
 * 面接の予定と Zoom/Meet の面接リンクを設定する（SOCAIAGENT-911）。
 * 面接リンクは選んだツールの https の URL だけを受け付ける（サーバーでも同じ検証をする）。
 */
export function InterviewDialog({
  open,
  studentLabel,
  defaultStage,
  onClose,
  onSubmit,
}: {
  open: boolean
  studentLabel: string
  defaultStage: InterviewStage
  onClose: () => void
  onSubmit: (input: CreateInterviewInput) => Promise<void>
}) {
  const titleId = useId()
  const [stage, setStage] = useState<InterviewStage>(defaultStage)
  const [at, setAt] = useState('')
  const [provider, setProvider] = useState<MeetingProvider>('zoom')
  const [url, setUrl] = useState('')
  const [touched, setTouched] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  const trimmedUrl = url.trim()
  const urlOk = isAllowedMeetingUrl(provider, trimmedUrl)
  const atOk = at !== '' && !Number.isNaN(new Date(at).getTime())
  const canSubmit = urlOk && atOk && !saving

  const submit = async () => {
    setTouched(true)
    if (!urlOk || !atOk) return
    setSaving(true)
    setError('')
    try {
      await onSubmit({
        stage,
        // datetime-local は端末のタイムゾーンの時刻。UTC に直して送る。
        scheduled_at: new Date(at).toISOString(),
        meeting_provider: provider,
        meeting_url: trimmedUrl,
      })
    } catch (e) {
      setError(e instanceof Error ? e.message : '面接を設定できませんでした')
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onClose={saving ? undefined : onClose} aria-labelledby={titleId} fullWidth maxWidth="sm">
      <DialogTitle id={titleId}>面接を設定（{studentLabel}）</DialogTitle>
      <DialogContent>
        <Stack spacing={2.5} sx={{ pt: 1 }}>
          {error && <Alert severity="error">{error}</Alert>}
          <FormControl fullWidth>
            <InputLabel id={`${titleId}-stage`}>面接の段階</InputLabel>
            <Select
              labelId={`${titleId}-stage`}
              label="面接の段階"
              value={stage}
              onChange={(e) => setStage(INTERVIEW_STAGES.find((s) => s === e.target.value) ?? 'first')}
            >
              {INTERVIEW_STAGES.map((s) => (
                <MenuItem key={s} value={s}>
                  {SELECTION_STAGE_LABELS[s]}
                </MenuItem>
              ))}
            </Select>
          </FormControl>
          <TextField
            label="日時"
            type="datetime-local"
            value={at}
            onChange={(e) => setAt(e.target.value)}
            required
            error={touched && !atOk}
            helperText={touched && !atOk ? '面接の日時を入力してください' : ' '}
            slotProps={{ inputLabel: { shrink: true } }}
          />
          <FormControl>
            <FormLabel id={`${titleId}-provider`}>面接ツール</FormLabel>
            <RadioGroup
              row
              aria-labelledby={`${titleId}-provider`}
              value={provider}
              onChange={(e) => setProvider(e.target.value === 'meet' ? 'meet' : 'zoom')}
            >
              {(['zoom', 'meet'] as const).map((p) => (
                <FormControlLabel
                  key={p}
                  value={p}
                  control={<Radio />}
                  label={MEETING_PROVIDER_LABELS[p]}
                  sx={{ minHeight: 44 }}
                />
              ))}
            </RadioGroup>
          </FormControl>
          <TextField
            label="面接リンク"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            onBlur={() => setTouched(true)}
            required
            inputMode="url"
            placeholder={URL_EXAMPLES[provider]}
            error={touched && !urlOk}
            helperText={
              touched && !urlOk
                ? `${MEETING_PROVIDER_LABELS[provider]} の https の URL を入力してください`
                : `${MEETING_PROVIDER_LABELS[provider]} の会議 URL を貼り付けます。学生の参加ボタンになります。`
            }
          />
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={saving}>
          キャンセル
        </Button>
        <Button variant="contained" onClick={() => void submit()} disabled={!canSubmit && touched}>
          {saving ? '保存中…' : '設定する'}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

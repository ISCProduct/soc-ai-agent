'use client'

import { useCallback, useEffect, useId, useState } from 'react'
import Link from 'next/link'
import {
  Box,
  Button,
  Checkbox,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  FormControlLabel,
  FormGroup,
  FormLabel,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  TextField,
  Typography,
} from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { ErrorState } from '@/components/common/ErrorState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { INTERVIEW_STAGES, SELECTION_STAGE_LABELS, type InterviewStage } from '@/lib/selection-interview'
import { slotDay, slotTimeRange } from '@/lib/scheduling'
import {
  companySchedulingService,
  jstDateAfter,
  jstDayEnd,
  jstDayStart,
  type Interviewer,
  type SchedulingRequest,
} from '@/lib/company/scheduling'

const DURATIONS = [30, 45, 60, 90]

/**
 * 面接官の Google カレンダーの空き時間から面接の候補を作り、学生に知らせる（SOCAIAGENT-923）。
 * 候補は「面接を入れてよい時間帯」（設定画面）の中で、選んだ面接官全員が空いている時間だけ。
 */
export function SchedulingDialog({
  applicationId,
  studentLabel,
  defaultStage,
  myUserId,
  onClose,
  onCreated,
}: {
  applicationId: number
  studentLabel: string
  defaultStage: InterviewStage
  myUserId: number | null
  onClose: () => void
  onCreated: (req: SchedulingRequest) => void
}) {
  const titleId = useId()
  const [interviewers, setInterviewers] = useState<Interviewer[] | null>(null)
  const [latest, setLatest] = useState<SchedulingRequest | null>(null)
  const [loadError, setLoadError] = useState(false)
  const [loading, setLoading] = useState(true)
  const [stage, setStage] = useState<InterviewStage>(defaultStage)
  const [duration, setDuration] = useState(60)
  const [from, setFrom] = useState(() => jstDateAfter(1))
  const [to, setTo] = useState(() => jstDateAfter(14))
  const [chosen, setChosen] = useState<number[]>([])
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  const load = useCallback(async () => {
    setLoading(true)
    setLoadError(false)
    try {
      const [list, last] = await Promise.all([
        companySchedulingService.interviewers(),
        companySchedulingService.latest(applicationId),
      ])
      setInterviewers(list)
      setLatest(last)
      // 自分が連携済みなら、自分を最初から選んでおく
      setChosen((prev) => (prev.length > 0 ? prev : list.filter((i) => i.connected && i.id === myUserId).map((i) => i.id)))
    } catch {
      setLoadError(true)
    } finally {
      setLoading(false)
    }
  }, [applicationId, myUserId])

  useEffect(() => {
    void load()
  }, [load])

  const periodError = from && to && from > to ? '終了日は開始日以降にしてください' : ''
  const canSubmit = !saving && !loading && !loadError && chosen.length > 0 && from !== '' && to !== '' && !periodError

  const submit = async () => {
    setSaving(true)
    setError('')
    try {
      const req = await companySchedulingService.create(applicationId, {
        stage,
        duration_min: duration,
        window_from: jstDayStart(from),
        window_to: jstDayEnd(to),
        interviewer_ids: chosen,
      })
      onCreated(req)
    } catch (e) {
      setError(e instanceof Error ? e.message : '候補を作れませんでした')
    } finally {
      setSaving(false)
    }
  }

  const toggle = (id: number) =>
    setChosen((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))

  return (
    <Dialog open onClose={() => { if (!saving) onClose() }} fullWidth maxWidth="sm" aria-labelledby={titleId}>
      <DialogTitle id={titleId}>面接の日程を調整（{studentLabel}）</DialogTitle>
      <DialogContent>
        {loading && interviewers === null ? (
          <ListSkeleton rows={2} label="面接官を読み込み中" />
        ) : loadError ? (
          <ErrorState
            title="面接官の情報を取得できませんでした"
            description="通信状態を確認して、もう一度お試しください。"
            onRetry={() => void load()}
            retrying={loading}
          />
        ) : (
          <Stack spacing={2.5} sx={{ mt: 1 }}>
            <Typography variant="body2" color="text.secondary">
              選んだ面接官全員の Google カレンダーが空いている時間から、候補を最大 40 件作って学生に知らせます。
              学生が選ぶと、先頭の面接官のカレンダーに Google Meet 付きの予定が入ります。
            </Typography>

            {latest && latest.status !== 'cancelled' && (
              <Alert severity="info">
                {latest.status === 'confirmed' && latest.confirmed_slot
                  ? `前回の日程調整は ${slotDay(latest.confirmed_slot.start_at)} ${slotTimeRange(latest.confirmed_slot)} で確定しています。`
                  : `前回の日程調整（候補 ${latest.slots.length} 件）は学生の回答待ちです。新しく作ると、前回の候補は選べなくなります。`}
              </Alert>
            )}

            {error && (
              <Alert severity="error" role="alert">
                {error}
              </Alert>
            )}

            <FormControl fullWidth>
              <InputLabel id={`${titleId}-stage`}>面接の段階</InputLabel>
              <Select labelId={`${titleId}-stage`} label="面接の段階" value={stage} onChange={(e) => setStage(e.target.value as InterviewStage)}>
                {INTERVIEW_STAGES.map((s) => (
                  <MenuItem key={s} value={s}>{SELECTION_STAGE_LABELS[s]}</MenuItem>
                ))}
              </Select>
            </FormControl>

            <FormControl fullWidth>
              <InputLabel id={`${titleId}-duration`}>面接の長さ</InputLabel>
              <Select labelId={`${titleId}-duration`} label="面接の長さ" value={duration} onChange={(e) => setDuration(Number(e.target.value))}>
                {DURATIONS.map((d) => (
                  <MenuItem key={d} value={d}>{d}分</MenuItem>
                ))}
              </Select>
            </FormControl>

            <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
              <TextField
                label="候補を探す期間（開始日）"
                type="date"
                required
                value={from}
                onChange={(e) => setFrom(e.target.value)}
                slotProps={{ inputLabel: { shrink: true } }}
                fullWidth
              />
              <TextField
                label="終了日（この日を含む）"
                type="date"
                required
                value={to}
                onChange={(e) => setTo(e.target.value)}
                error={periodError !== ''}
                helperText={periodError || '31日以内'}
                slotProps={{ inputLabel: { shrink: true } }}
                fullWidth
              />
            </Stack>

            <FormControl component="fieldset">
              <FormLabel component="legend">面接官 *</FormLabel>
              <FormGroup>
                {(interviewers ?? []).map((i) => (
                  <FormControlLabel
                    key={i.id}
                    control={<Checkbox checked={chosen.includes(i.id)} onChange={() => toggle(i.id)} disabled={!i.connected} />}
                    label={i.connected ? i.name : `${i.name}（Google カレンダー未連携）`}
                  />
                ))}
              </FormGroup>
              <Box>
                <Typography variant="caption" color="text.secondary">
                  面接官は各自が「設定」の「カレンダー連携」で Google カレンダーを連携してください。{' '}
                  <Link href="/company-portal/settings">設定を開く</Link>
                </Typography>
              </Box>
            </FormControl>
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={saving}>キャンセル</Button>
        <Button variant="contained" onClick={() => void submit()} disabled={!canSubmit}>
          {saving ? 'カレンダーを確認しています...' : '候補を作って学生に送る'}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

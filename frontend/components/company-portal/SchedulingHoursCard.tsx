'use client'

import { useCallback, useEffect, useState } from 'react'
import { Button, Checkbox, FormControl, FormControlLabel, FormGroup, FormLabel, Paper, Stack, TextField, Typography } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { ErrorState } from '@/components/common/ErrorState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { WEEKDAY_LABELS, companySchedulingService, type SchedulingHours } from '@/lib/company/scheduling'

// 月曜始まりで並べる
const WEEKDAY_ORDER = [1, 2, 3, 4, 5, 6, 0]

/**
 * 面接を入れてよい時間帯（企業ごと。SOCAIAGENT-923）。日程調整の候補はこの中からだけ作る。
 * 変更は管理者のみ。担当者には今の設定を見せる。
 */
export function SchedulingHoursCard({ isOwner }: { isOwner: boolean }) {
  const [form, setForm] = useState<SchedulingHours | null>(null)
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState(false)
  const [saving, setSaving] = useState(false)
  const [result, setResult] = useState<{ severity: 'success' | 'error'; message: string } | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    setLoadError(false)
    try {
      setForm(await companySchedulingService.hours())
    } catch {
      setLoadError(true)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const timeError = form && form.start >= form.end ? '終了の時刻は開始より後にしてください' : ''
  const dayError = form && form.weekdays.length === 0 ? '曜日を1つ以上選んでください' : ''

  const save = async () => {
    if (!form) return
    setSaving(true)
    setResult(null)
    try {
      setForm(await companySchedulingService.saveHours(form))
      setResult({ severity: 'success', message: '面接を入れてよい時間帯を保存しました。' })
    } catch (e) {
      setResult({ severity: 'error', message: e instanceof Error ? e.message : '保存できませんでした' })
    } finally {
      setSaving(false)
    }
  }

  const toggleDay = (d: number) =>
    setForm((f) => (f ? { ...f, weekdays: f.weekdays.includes(d) ? f.weekdays.filter((x) => x !== d) : [...f.weekdays, d] } : f))

  return (
    <Paper elevation={0} sx={{ border: '1px solid', borderColor: 'divider', borderRadius: '4px', p: 3, mb: 3 }}>
      <Typography variant="h6" component="h2" gutterBottom>
        面接を入れてよい時間帯
      </Typography>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
        日程調整の候補は、この曜日と時間の中で面接官全員が空いている時間から作ります（日本時間）。
      </Typography>
      {result && (
        <Alert severity={result.severity} role="alert" sx={{ mb: 2 }} onClose={() => setResult(null)}>
          {result.message}
        </Alert>
      )}
      {loading && form === null ? (
        <ListSkeleton rows={1} rowHeight={56} label="面接を入れてよい時間帯を読み込み中" />
      ) : loadError || form === null ? (
        <ErrorState
          title="面接を入れてよい時間帯を取得できませんでした"
          description="通信状態を確認して、もう一度お試しください。"
          onRetry={() => void load()}
          retrying={loading}
        />
      ) : (
        <Stack spacing={2}>
          <FormControl component="fieldset" error={dayError !== ''} disabled={!isOwner}>
            <FormLabel component="legend">曜日</FormLabel>
            <FormGroup row>
              {WEEKDAY_ORDER.map((d) => (
                <FormControlLabel
                  key={d}
                  control={<Checkbox checked={form.weekdays.includes(d)} onChange={() => toggleDay(d)} />}
                  label={WEEKDAY_LABELS[d]}
                />
              ))}
            </FormGroup>
            {dayError && <Typography variant="caption" color="error">{dayError}</Typography>}
          </FormControl>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
            <TextField
              label="開始"
              type="time"
              value={form.start}
              onChange={(e) => setForm({ ...form, start: e.target.value })}
              disabled={!isOwner}
              slotProps={{ inputLabel: { shrink: true }, htmlInput: { step: 1800 } }}
            />
            <TextField
              label="終了"
              type="time"
              value={form.end}
              onChange={(e) => setForm({ ...form, end: e.target.value })}
              disabled={!isOwner}
              error={timeError !== ''}
              helperText={timeError}
              slotProps={{ inputLabel: { shrink: true }, htmlInput: { step: 1800 } }}
            />
          </Stack>
          {isOwner ? (
            <div>
              <Button variant="contained" onClick={() => void save()} disabled={saving || timeError !== '' || dayError !== ''}>
                {saving ? '保存しています...' : '時間帯を保存'}
              </Button>
            </div>
          ) : (
            <Typography variant="body2" color="text.secondary">時間帯の変更は管理者のみ行えます。</Typography>
          )}
        </Stack>
      )}
    </Paper>
  )
}

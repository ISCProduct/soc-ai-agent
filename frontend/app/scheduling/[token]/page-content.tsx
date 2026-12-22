'use client'

import { useCallback, useEffect, useState } from 'react'
import Link from 'next/link'
import {
  Box,
  Button,
  FormControlLabel,
  Paper,
  Radio,
  RadioGroup,
  Stack,
  Typography,
} from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { ErrorState } from '@/components/common/ErrorState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { SELECTION_STAGE_LABELS } from '@/lib/selection-interview'
import {
  SchedulingError,
  groupSlotsByDay,
  schedulingService,
  slotDay,
  slotTimeRange,
  type StudentScheduling,
} from '@/lib/scheduling'

/**
 * 企業から届いた面接の候補日時から1つ選んで確定する（SOCAIAGENT-923）。
 * 確定するときに面接官の空きを確かめ直す。埋まっていたら理由を出して候補を読み直す。
 */
export default function PageContent({ token }: { token: string }) {
  const [data, setData] = useState<StudentScheduling | null>(null)
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState<SchedulingError | null>(null)
  const [selected, setSelected] = useState<number | null>(null)
  const [confirming, setConfirming] = useState(false)
  const [confirmError, setConfirmError] = useState('')

  const load = useCallback(async () => {
    setLoading(true)
    setLoadError(null)
    try {
      const d = await schedulingService.get(token)
      setData(d)
      setSelected((prev) => (prev !== null && d.slots.some((s) => s.id === prev) ? prev : null))
    } catch (e) {
      setLoadError(e instanceof SchedulingError ? e : new SchedulingError('候補日時を取得できませんでした。', 0))
    } finally {
      setLoading(false)
    }
  }, [token])

  useEffect(() => {
    void load()
  }, [load])

  const confirmSlot = async () => {
    if (selected === null) return
    setConfirming(true)
    setConfirmError('')
    try {
      setData(await schedulingService.choose(token, selected))
    } catch (e) {
      setConfirmError(e instanceof Error ? e.message : '確定できませんでした。もう一度お試しください。')
      // 埋まった・確定済みなどは、今の候補を読み直して見せる
      if (e instanceof SchedulingError && e.status === 409) await load()
    } finally {
      setConfirming(false)
    }
  }

  const stageLabel = data ? SELECTION_STAGE_LABELS[data.stage] : ''

  return (
    <Box sx={{ maxWidth: 720, mx: 'auto', p: { xs: 2, sm: 3 } }}>
      <Typography variant="h5" component="h1" fontWeight="bold" sx={{ mb: 1 }}>
        面接の日時を選ぶ
      </Typography>

      {loading && data === null ? (
        <ListSkeleton rows={3} label="面接の候補日時を読み込み中" />
      ) : loadError ? (
        loadError.status === 404 ? (
          <ErrorState
            title="日程調整が見つかりません"
            description="リンクが正しいか、応募したアカウントでログインしているかを確認してください。"
          />
        ) : (
          <ErrorState
            title="面接の候補日時を取得できませんでした"
            description={loadError.status === 0 ? loadError.message : '時間をおいて、もう一度お試しください。'}
            onRetry={() => void load()}
            retrying={loading}
          />
        )
      ) : data ? (
        <>
          <Typography variant="body1" sx={{ mb: 2 }}>
            {data.company_name} の{stageLabel}（{data.duration_min}分）
          </Typography>

          {confirmError && (
            <Alert severity="error" sx={{ mb: 2 }} onClose={() => setConfirmError('')}>
              {confirmError}
            </Alert>
          )}

          {data.status === 'confirmed' && data.confirmed_slot ? (
            <Paper variant="outlined" sx={{ p: 3 }}>
              <Alert severity="success" role="alert" sx={{ mb: 2 }}>
                面接の日時が確定しました。
              </Alert>
              <Typography variant="h6" component="p" sx={{ mb: 1 }}>
                {slotDay(data.confirmed_slot.start_at)} {slotTimeRange(data.confirmed_slot)}
              </Typography>
              <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
                参加リンク（Google Meet）は選考管理の画面に表示されます。
              </Typography>
              <Button component={Link} href="/applications" variant="contained">
                選考管理で参加リンクを見る
              </Button>
            </Paper>
          ) : data.status === 'open' ? (
            <Paper variant="outlined" sx={{ p: { xs: 2, sm: 3 } }}>
              <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
                都合のよい日時を1つ選んでください。確定すると企業の面接官のカレンダーに予定が入ります。
                選んだ時間がすでに埋まっていた場合は、別の候補を選んでください。
              </Typography>
              <RadioGroup
                aria-label="面接の候補日時"
                value={selected === null ? '' : String(selected)}
                onChange={(e) => setSelected(Number(e.target.value))}
              >
                <Stack spacing={2}>
                  {groupSlotsByDay(data.slots).map((g) => (
                    <Box key={g.day} component="fieldset" sx={{ border: 0, p: 0, m: 0 }}>
                      <Typography component="legend" variant="subtitle1" fontWeight="bold" sx={{ mb: 0.5 }}>
                        {g.day}
                      </Typography>
                      <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1 }}>
                        {g.slots.map((s) => (
                          <FormControlLabel
                            key={s.id}
                            value={String(s.id)}
                            control={<Radio />}
                            label={slotTimeRange(s)}
                            sx={{
                              m: 0,
                              pr: 1.5,
                              minHeight: 44,
                              border: 1,
                              borderColor: selected === s.id ? 'primary.main' : 'divider',
                              borderRadius: 1,
                            }}
                          />
                        ))}
                      </Box>
                    </Box>
                  ))}
                </Stack>
              </RadioGroup>
              <Button
                variant="contained"
                size="large"
                sx={{ mt: 3 }}
                disabled={selected === null || confirming}
                onClick={() => void confirmSlot()}
              >
                {confirming ? '確定しています...' : 'この日時で確定する'}
              </Button>
            </Paper>
          ) : (
            <Paper variant="outlined" sx={{ p: 3 }}>
              <Typography variant="body1" sx={{ mb: 1 }}>
                {data.status === 'expired'
                  ? '候補の日時がすべて過ぎました。'
                  : 'この日程調整は取り消されました。'}
              </Typography>
              <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
                {data.status === 'expired'
                  ? '企業から新しい候補が届くのを待つか、企業に問い合わせてください。'
                  : '企業から新しい候補が届いている場合は、通知から開いてください。'}
              </Typography>
              <Button component={Link} href="/applications" variant="outlined">
                選考管理を開く
              </Button>
            </Paper>
          )}
        </>
      ) : null}
    </Box>
  )
}

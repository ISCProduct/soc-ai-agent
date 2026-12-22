'use client'

import { useCallback, useEffect, useState } from 'react'
import { Box, Button, Paper, Stack, Typography } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { ErrorState } from '@/components/common/ErrorState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import {
  CALENDAR_PROVIDER_LABELS,
  calendarCallbackResult,
  companyCalendarService,
  type CalendarConnection,
  type CalendarProvider,
} from '@/lib/company/calendar'

const dateFormatter = new Intl.DateTimeFormat('ja-JP', { dateStyle: 'medium', timeZone: 'Asia/Tokyo' })

/**
 * 面接官本人のカレンダー連携（SOCAIAGENT-923）。
 * 連携すると、面接の日程調整で空き時間から候補を作れるようになる。予定の中身は読まない。
 */
export function CalendarConnectionCard() {
  const [connections, setConnections] = useState<CalendarConnection[] | null>(null)
  const [loadError, setLoadError] = useState(false)
  const [loading, setLoading] = useState(true)
  const [result, setResult] = useState<{ severity: 'success' | 'error'; message: string } | null>(null)
  const [busy, setBusy] = useState<CalendarProvider | null>(null)
  const [confirming, setConfirming] = useState<CalendarProvider | null>(null)
  const [disconnectError, setDisconnectError] = useState('')
  const [completing, setCompleting] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    setLoadError(false)
    try {
      setConnections(await companyCalendarService.list())
    } catch {
      setLoadError(true)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    // 連携の画面から戻ったら、完了コードを送って連携を保存する（本人のときだけ保存される）。
    // 再読み込みで同じ処理が走らないよう、先にクエリを消す。
    const params = new URLSearchParams(window.location.search)
    const callback = calendarCallbackResult(params)
    if (callback) {
      params.delete('calendar_complete')
      params.delete('calendar_error')
      const rest = params.toString()
      window.history.replaceState(null, '', window.location.pathname + (rest ? `?${rest}` : ''))
    }
    if (callback && 'complete' in callback) {
      setCompleting(true)
      companyCalendarService
        .complete(callback.complete)
        .then(() => setResult({ severity: 'success', message: 'Google カレンダーと連携しました。' }))
        .catch((e: unknown) =>
          setResult({ severity: 'error', message: e instanceof Error ? e.message : 'Google カレンダーと連携できませんでした。' }),
        )
        .finally(() => {
          setCompleting(false)
          void load()
        })
      return
    }
    if (callback) setResult(callback)
    void load()
  }, [load])

  const connect = async (provider: CalendarProvider) => {
    setBusy(provider)
    setResult(null)
    try {
      window.location.href = await companyCalendarService.startUrl(provider)
    } catch (e) {
      setResult({ severity: 'error', message: e instanceof Error ? e.message : '連携を開始できませんでした' })
      setBusy(null)
    }
  }

  const disconnect = async () => {
    if (!confirming) return
    setDisconnectError('')
    try {
      await companyCalendarService.disconnect(confirming)
      setConfirming(null)
      setResult({ severity: 'success', message: `${CALENDAR_PROVIDER_LABELS[confirming]}の連携を解除しました。` })
      await load()
    } catch (e) {
      setDisconnectError(e instanceof Error ? e.message : '連携を解除できませんでした')
    }
  }

  return (
    <Paper elevation={0} sx={{ border: '1px solid', borderColor: 'divider', borderRadius: '4px', p: 3, mb: 3 }}>
      <Typography variant="h6" component="h2" gutterBottom>
        カレンダー連携
      </Typography>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
        あなたのカレンダーの空き時間から、面接の候補日時を作ります。読み取るのは空いているかどうかだけで、予定の中身は保存しません。
        面接が確定すると、カレンダーに予定が入ります。
      </Typography>

      {result && (
        // 操作の結果として後から出すので、成功も role="alert" で読み上げる（components/common/Alert の注意）
        <Alert severity={result.severity} role="alert" sx={{ mb: 2 }} onClose={() => setResult(null)}>
          {result.message}
        </Alert>
      )}

      {completing ? (
        <ListSkeleton rows={2} rowHeight={56} label="カレンダーの連携を完了しています" />
      ) : loading && connections === null ? (
        <ListSkeleton rows={2} rowHeight={56} label="カレンダー連携の状態を読み込み中" />
      ) : loadError ? (
        <ErrorState
          title="カレンダー連携の状態を取得できませんでした"
          description="通信状態を確認して、もう一度お試しください。"
          onRetry={() => void load()}
          retrying={loading}
        />
      ) : (
        <Stack spacing={1.5}>
          {(connections ?? []).map((c) => (
            <Box
              key={c.provider}
              sx={{
                display: 'flex',
                flexWrap: 'wrap',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 1,
                p: 1.5,
                border: 1,
                borderColor: 'divider',
                borderRadius: 1,
              }}
            >
              <Box>
                <Typography variant="subtitle1" component="p">
                  {CALENDAR_PROVIDER_LABELS[c.provider]}
                </Typography>
                <Typography variant="body2" color="text.secondary">
                  {!c.available
                    ? '準備中です'
                    : c.connected
                      ? `連携済み${c.connected_at ? `（${dateFormatter.format(new Date(c.connected_at))}）` : ''}`
                      : '未連携'}
                </Typography>
              </Box>
              {c.available &&
                (c.connected ? (
                  <Button variant="outlined" color="inherit" onClick={() => { setDisconnectError(''); setConfirming(c.provider) }}>
                    連携を解除
                  </Button>
                ) : (
                  <Button variant="contained" disabled={busy !== null} onClick={() => void connect(c.provider)}>
                    {busy === c.provider ? '移動しています...' : `${CALENDAR_PROVIDER_LABELS[c.provider]}と連携する`}
                  </Button>
                ))}
            </Box>
          ))}
        </Stack>
      )}

      <ConfirmDialog
        open={confirming !== null}
        title="カレンダーの連携を解除しますか？"
        message="解除すると、空き時間からの面接の候補が作れなくなります。保存していた連携の情報は削除します。"
        confirmLabel="連携を解除"
        destructive
        error={disconnectError}
        onConfirm={disconnect}
        onCancel={() => setConfirming(null)}
      />
    </Paper>
  )
}

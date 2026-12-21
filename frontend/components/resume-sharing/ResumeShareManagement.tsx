'use client'

import { useEffect, useState } from 'react'
import { Button, Dialog, DialogActions, DialogContent, DialogTitle, Paper, Stack, Typography } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { resumeSharing, type ActiveResumeShare } from '@/lib/resume-sharing'

export function ResumeShareManagement() {
  const [shares, setShares] = useState<ActiveResumeShare[] | null>(null)
  const [attempt, setAttempt] = useState(0)
  const [loadFailed, setLoadFailed] = useState(false)
  const [target, setTarget] = useState<ActiveResumeShare | null>(null)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  useEffect(() => {
    const controller = new AbortController()
    void resumeSharing.list(controller.signal).then((items) => {
      if (!controller.signal.aborted) setShares(items)
    }).catch(() => {
      if (!controller.signal.aborted) setLoadFailed(true)
    })
    return () => controller.abort()
  }, [attempt])

  async function revoke() {
    if (!target || pending) return
    setPending(true)
    setError('')
    try {
      await resumeSharing.revoke(target.id)
      setShares((prev) => prev?.filter((share) => share.id !== target.id) ?? [])
      setNotice(`${target.company_name}への共有を取り消しました。`)
      setTarget(null)
    } catch {
      setError('共有を取り消せませんでした。もう一度お試しください。')
    } finally {
      setPending(false)
    }
  }

  return (
    <Paper component="section" id="resume-shares" variant="outlined" sx={{ p: { xs: 2, sm: 3 }, mt: 3 }}
      aria-labelledby="resume-shares-title">
      <Stack spacing={2}>
        <Typography component="h2" variant="h6" id="resume-shares-title">履歴書の共有</Typography>
        <Typography variant="body2">選考終了や公開設定の変更によって企業が閲覧できない場合でも、取り消していない共有の同意記録はここで確認できます。</Typography>
        {loadFailed ? (
          <Alert severity="error" action={<Button onClick={() => {
            setLoadFailed(false)
            setAttempt((value) => value + 1)
          }}>再読み込み</Button>}>共有状況を読み込めませんでした。</Alert>
        ) : shares === null ? (
          <Typography role="status">共有状況を読み込んでいます</Typography>
        ) : shares.length === 0 ? (
          <Typography variant="body2">共有中の履歴書はありません。</Typography>
        ) : shares.map((share) => (
          <Stack key={share.id} direction={{ xs: 'column', sm: 'row' }} spacing={1} justifyContent="space-between">
            <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>
              {share.company_name} · {share.filename || '履歴書PDF'} · {new Date(share.shared_at).toLocaleString('ja-JP')}
            </Typography>
            <Button aria-label={`${share.company_name}への${share.filename || '履歴書PDF'}の共有を取り消す`} sx={{ alignSelf: { xs: 'flex-start', sm: 'center' }, flexShrink: 0 }} onClick={() => {
              setError('')
              setNotice('')
              setTarget(share)
            }}>共有を取り消す</Button>
          </Stack>
        ))}
        {notice && <Alert severity="success" role="alert">{notice}</Alert>}
      </Stack>
      <Dialog open={Boolean(target)} onClose={pending ? undefined : () => setTarget(null)} aria-labelledby="resume-revoke-title">
        <DialogTitle id="resume-revoke-title">履歴書の共有を取り消しますか</DialogTitle>
        <DialogContent>
          <Typography>
            {target?.company_name}はこの共有から履歴書を開けなくなります。
            取り消した後、同じ応募やスカウトから再共有することはできません。
          </Typography>
          {error && <Alert severity="error" sx={{ mt: 2 }}>{error}</Alert>}
        </DialogContent>
        <DialogActions>
          <Button disabled={pending} onClick={() => setTarget(null)}>キャンセル</Button>
          <Button color="error" disabled={pending} onClick={() => void revoke()}>{pending ? '処理中…' : '取り消す'}</Button>
        </DialogActions>
      </Dialog>
    </Paper>
  )
}

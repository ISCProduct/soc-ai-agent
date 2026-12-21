'use client'

import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { Button, Dialog, DialogActions, DialogContent, DialogTitle, MenuItem, Stack, TextField, Typography } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { resumeSharing, type ResumeOption, type ResumeShareContext } from '@/lib/resume-sharing'

type Props = {
  company: string
  action: '応募' | '承諾'
  onClose: () => void
  onSubmit: () => Promise<ResumeShareContext | null>
  children?: ReactNode
}

export function ResumeConsentDialog({ company, action, onClose, onSubmit, children }: Props) {
  const titleId = useId()
  const [options, setOptions] = useState<ResumeOption[] | null>(null)
  const [loadError, setLoadError] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const [selected, setSelected] = useState(0)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [context, setContext] = useState<ResumeShareContext | null>(null)
  const submitting = useRef(false)

  useEffect(() => {
    const controller = new AbortController()
    void resumeSharing.documents(controller.signal).then((docs) => {
      if (!controller.signal.aborted) setOptions(docs)
    }).catch(() => {
      if (!controller.signal.aborted) setLoadError(true)
    })
    return () => controller.abort()
  }, [attempt])

  async function submit() {
    if (submitting.current) return
    submitting.current = true
    setPending(true)
    setError('')
    try {
      const saved = context ?? await onSubmit()
      if (!saved) {
        setError(`${action}の処理を確認できませんでした。もう一度お試しください。`)
        return
      }
      if (selected) {
        setContext(saved)
        try {
          await resumeSharing.create(saved, selected)
        } catch (cause) {
          const detail = cause instanceof Error ? cause.message : '通信エラー'
          setError(`${action}は完了しました。履歴書の共有に失敗しました。${detail}`)
          return
        }
      }
      onClose()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : `${action}に失敗しました。もう一度お試しください。`)
    } finally {
      submitting.current = false
      setPending(false)
    }
  }

  return (
    <Dialog open fullWidth maxWidth="sm" onClose={pending ? undefined : onClose} aria-labelledby={titleId}>
      <DialogTitle id={titleId}>{company}への{action}</DialogTitle>
      <DialogContent>
        <Stack spacing={2}>
          {!context && children}
          <Typography variant="body2">
            履歴書を選択して進むと、その版を{company}の担当者に共有します。共有は任意で、選考管理から取り消せます。
            公開設定をオフにしたり、この企業をブロックしたりすると、企業は履歴書を開けなくなります。
            {action === '承諾' ? 'スカウトを辞退した場合も開けなくなります。' : '選考が終了した場合も開けなくなります。'}
          </Typography>
          {loadError ? (
            <Alert severity="warning" role="alert" action={<Button onClick={() => {
              setLoadError(false)
              setAttempt((value) => value + 1)
            }}>再読み込み</Button>}>
              履歴書を取得できませんでした。共有せずに進めます。
            </Alert>
          ) : options === null ? (
            <Typography role="status" variant="body2">履歴書を読み込んでいます</Typography>
          ) : options.length === 0 ? (
            <Typography variant="body2">共有できる履歴書PDFがありません。</Typography>
          ) : (
            <TextField select fullWidth label="共有する履歴書（任意）" value={selected}
              disabled={pending || Boolean(context)} onChange={(event) => setSelected(Number(event.target.value))}>
              <MenuItem value={0}>共有しない</MenuItem>
              {options.map((doc) => (
                <MenuItem key={doc.id} value={doc.id} sx={{ whiteSpace: 'normal', overflowWrap: 'anywhere' }}>
                  {doc.filename || '履歴書PDF'}（{new Date(doc.created_at).toLocaleString('ja-JP')}、版 {doc.id}）
                </MenuItem>
              ))}
            </TextField>
          )}
          {error && <Alert severity="error">{error}</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button disabled={pending} onClick={onClose}>{context ? '閉じる' : 'キャンセル'}</Button>
        <Button variant="contained" disabled={pending} onClick={() => void submit()}>
          {pending ? '処理中…' : context ? '共有を再試行' : `${action}する`}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

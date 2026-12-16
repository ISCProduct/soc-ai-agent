'use client'

import { useId, useState } from 'react'
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle, TextField } from '@mui/material'
import {
  RESULT_DISCLOSE_MAX_DAYS,
  defaultResultDiscloseAt,
  maxResultDiscloseAt,
  resultDiscloseError,
} from '@/lib/selection-interview'

/**
 * 不合格にする確認と、結果を学生に見せ始める日時の指定（SOCAIAGENT-911）。
 * 選考ステータスは不採用になるが、公開日時までは学生に不合格前の状態を見せ、通知も公開日時に出す。
 */
export function RejectDialog({
  open,
  studentLabel,
  onClose,
  onConfirm,
}: {
  open: boolean
  studentLabel: string
  onClose: () => void
  /** resultDiscloseAt は UTC の ISO 8601 */
  onConfirm: (resultDiscloseAt: string) => Promise<void>
}) {
  const titleId = useId()
  const descriptionId = useId()
  // 開いた時点を基準にする（入力中に既定値や上限が動かないように）。
  const [openedAt] = useState(() => new Date())
  const [at, setAt] = useState(() => defaultResultDiscloseAt(openedAt))
  const [touched, setTouched] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  const inputError = resultDiscloseError(at, new Date())

  const submit = async () => {
    setTouched(true)
    if (inputError) return
    setSaving(true)
    setError('')
    try {
      // datetime-local は端末のタイムゾーンの時刻。UTC に直して送る。
      await onConfirm(new Date(at).toISOString())
    } catch (e) {
      setError(e instanceof Error ? e.message : '更新できませんでした')
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog
      open={open}
      onClose={saving ? undefined : onClose}
      aria-labelledby={titleId}
      aria-describedby={descriptionId}
      fullWidth
      maxWidth="sm"
    >
      <DialogTitle id={titleId}>不合格にしますか</DialogTitle>
      <DialogContent>
        <DialogContentText id={descriptionId} sx={{ mb: 2 }}>
          {studentLabel}を不合格にし、選考ステータスも不採用にします。この操作は取り消せません。
          学生には公開日時まで不合格にする前の状態が見え、公開日時に結果が通知されます。
        </DialogContentText>
        {error && (
          <Alert severity="error" sx={{ mb: 2 }}>
            {error}
          </Alert>
        )}
        <TextField
          label="学生への公開日時"
          type="datetime-local"
          value={at}
          onChange={(e) => setAt(e.target.value)}
          onBlur={() => setTouched(true)}
          error={touched && inputError !== null}
          helperText={
            touched && inputError ? inputError : `既定は翌日の10時です。今の日時にするとすぐに公開します（${RESULT_DISCLOSE_MAX_DAYS}日先まで）。`
          }
          slotProps={{ inputLabel: { shrink: true }, htmlInput: { max: maxResultDiscloseAt(openedAt) } }}
          fullWidth
          required
        />
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={saving} autoFocus>
          キャンセル
        </Button>
        <Button color="error" variant="contained" onClick={() => void submit()} disabled={saving}>
          不合格にする
        </Button>
      </DialogActions>
    </Dialog>
  )
}

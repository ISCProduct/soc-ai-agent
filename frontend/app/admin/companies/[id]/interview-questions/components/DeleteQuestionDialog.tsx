'use client'

import { Button, Dialog, DialogActions, DialogContent, DialogTitle, Typography } from '@mui/material'
import { ErrorAlert } from '@/components/common/ErrorAlert'

/** 面接質問の削除の確認 */
export function DeleteQuestionDialog({
  open,
  error,
  deleting,
  onClose,
  onConfirm,
}: {
  open: boolean
  error: string
  deleting: boolean
  onClose: () => void
  onConfirm: () => void
}) {
  return (
    <Dialog
      open={open}
      onClose={deleting ? undefined : onClose}
      maxWidth="xs"
      fullWidth
      aria-labelledby="admin-question-delete-title"
      aria-describedby="admin-question-delete-description"
    >
      <DialogTitle id="admin-question-delete-title">質問を削除しますか？</DialogTitle>
      <DialogContent>
        <Typography id="admin-question-delete-description" variant="body2">この操作は取り消せません。</Typography>
        <ErrorAlert error={error} sx={{ mt: 2, mb: 0 }} />
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2 }}>
        <Button onClick={onClose} disabled={deleting}>キャンセル</Button>
        <Button
          variant="contained"
          color="error"
          loading={deleting}
          onClick={onConfirm}
        >
          削除
        </Button>
      </DialogActions>
    </Dialog>
  )
}

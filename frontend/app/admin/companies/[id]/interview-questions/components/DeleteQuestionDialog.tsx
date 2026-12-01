'use client'

import { Button, Dialog, DialogActions, DialogContent, DialogTitle, Typography } from '@mui/material'

/** 面接質問の削除の確認 */
export function DeleteQuestionDialog({
  open,
  onClose,
  onConfirm,
}: {
  open: boolean
  onClose: () => void
  onConfirm: () => void
}) {
  return (
    <Dialog
      open={open}
      onClose={onClose}
      maxWidth="xs"
      fullWidth
      aria-labelledby="admin-question-delete-title"
      aria-describedby="admin-question-delete-description"
    >
      <DialogTitle id="admin-question-delete-title">質問を削除しますか？</DialogTitle>
      <DialogContent>
        <Typography id="admin-question-delete-description" variant="body2">この操作は取り消せません。</Typography>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2 }}>
        <Button onClick={onClose}>キャンセル</Button>
        <Button
          variant="contained"
          color="error"
          onClick={onConfirm}
        >
          削除
        </Button>
      </DialogActions>
    </Dialog>
  )
}

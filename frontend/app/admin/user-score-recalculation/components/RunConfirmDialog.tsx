import { Button, Dialog, DialogActions, DialogContent, DialogTitle, Typography } from '@mui/material'
import type { Preview } from '../types'

type RunConfirmDialogProps = {
  open: boolean
  preview: Preview | null
  onClose: () => void
  onConfirm: () => void
}

export function RunConfirmDialog({ open, preview, onClose, onConfirm }: RunConfirmDialogProps) {
  return (
    <Dialog
      open={open}
      onClose={onClose}
      aria-labelledby="user-score-start-title"
      aria-describedby="user-score-start-description"
    >
      <DialogTitle id="user-score-start-title">ユーザースコア再計算を開始しますか？</DialogTitle>
      <DialogContent id="user-score-start-description">
        <Typography>
          {preview?.eligible_sessions ?? 0} セッションを再計算します。費用概算は
          ${preview?.estimated_cost_usd.toFixed(4) ?? '0.0000'} USDです。
        </Typography>
        <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>
          実行中は一時停止でき、再開後は未処理分から続行します。
        </Typography>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>キャンセル</Button>
        <Button variant="contained" onClick={onConfirm}>開始する</Button>
      </DialogActions>
    </Dialog>
  )
}

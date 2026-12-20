'use client'

import { ErrorAlert } from '@/components/common/ErrorAlert'
import { Button, Dialog, DialogActions, DialogContent, DialogTitle, Typography } from '@mui/material'

type DeleteAccountDialogProps = {
  open: boolean
  /** 退会の処理中。処理中は Esc・幕のタップ・キャンセルで閉じない。 */
  deleting: boolean
  /** 退会に失敗したときの文言。ダイアログの中に出す（裏の画面に出すと見えない）。 */
  error?: string
  onDismissError: () => void
  onClose: () => void
  onConfirm: () => void
}

/** アカウントの退会の確認ダイアログ（#2212） */
export function DeleteAccountDialog({ open, deleting, error, onDismissError, onClose, onConfirm }: DeleteAccountDialogProps) {
  // 処理の最中に閉じると、結果（失敗の文言・ログイン画面への移動）を待たずに画面へ戻ってしまう。
  // 成功すると画面ごと移動し、失敗すると開いたまま中に文言を出す。
  const handleClose = () => {
    if (deleting) return
    onClose()
  }
  return (
    <Dialog open={open} onClose={handleClose} maxWidth="xs" fullWidth aria-labelledby="account-delete-title">
      <DialogTitle id="account-delete-title">アカウントを退会しますか？</DialogTitle>
      <DialogContent>
        {error && (
          <ErrorAlert error={error} sx={{ mb: 2 }} onClose={onDismissError} />
        )}
        <Typography variant="body2" color="text.secondary">
          退会後すぐにログインできなくなり、サービス上でのデータ閲覧もできなくなります。
          保管データ（チャット・面接録画・職務経歴書など）は12ヶ月後に完全削除されます。この操作は取り消せません。
        </Typography>
        <Typography variant="body2" component="ul" sx={{ pl: 2, mt: 1, color: 'text.secondary' }}>
          <li>退会直後: ログイン不可・データ閲覧不可</li>
          <li>12ヶ月後: チャット・スコア・マッチング結果を完全削除</li>
          <li>12ヶ月後: 面接練習の録画・レポートを完全削除</li>
          <li>12ヶ月後: 職務経歴書・アカウント情報を完全削除</li>
        </Typography>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2 }}>
        <Button onClick={handleClose} disabled={deleting}>
          キャンセル
        </Button>
        <Button onClick={onConfirm} color="error" variant="contained" disabled={deleting}>
          {deleting ? '退会処理中...' : '退会する'}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

import { Alert, Button } from '@mui/material'

/** 認証確認が一時的に失敗したときの表示（ログアウトしない）。再読み込みは認証確認の再実行 */
export function CompanyPortalAuthError({ message, retry }: { message: string; retry: () => void }) {
  return (
    <Alert
      severity="error"
      sx={{ mb: 2 }}
      action={
        <Button color="inherit" size="small" onClick={retry}>
          再読み込み
        </Button>
      }
    >
      {message}
    </Alert>
  )
}

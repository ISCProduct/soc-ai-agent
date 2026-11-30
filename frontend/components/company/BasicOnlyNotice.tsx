import { Typography } from '@mui/material'
import { Alert } from '@/components/common/Alert'

/** 公式情報（法人番号）が確認できていない企業は基本情報のみ表示している、という案内（SOCAIAGENT-827）。 */
export const BASIC_ONLY_MESSAGE = '公式情報の確認中のため基本情報のみ表示しています'

/** 詳細画面用。説明文などが空の理由を伝える。 */
export function BasicOnlyNotice() {
  return (
    <Alert severity="info" sx={{ mb: 2 }} data-testid="basic-only-notice">
      {BASIC_ONLY_MESSAGE}
    </Alert>
  )
}

/** 検索結果のカード用の短い表示。 */
export function BasicOnlyCaption() {
  return (
    <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.5 }} data-testid="basic-only-caption">
      {BASIC_ONLY_MESSAGE}
    </Typography>
  )
}

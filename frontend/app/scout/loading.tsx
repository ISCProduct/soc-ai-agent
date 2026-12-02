import { Skeleton } from '@mui/material'
import { RouteSkeleton } from '@/components/common/RouteSkeleton'

// 遷移先の読み込み中に、すぐ画面に出す（#2084）。画面と同じ形にし、画面の中の Skeleton へ大きく切り替わらないようにする（SOCAIAGENT-810）
export default function Loading() {
  return (
    <RouteSkeleton
      label="スカウトを読み込み中..."
      title="受け取ったスカウト"
      frameSx={{ maxWidth: 800, mx: 'auto', p: { xs: 2, sm: 3 } }}
      headerSx={{ mb: 1 }}
    >
      <Skeleton variant="rectangular" height={120} sx={{ mt: 2 }} />
    </RouteSkeleton>
  )
}

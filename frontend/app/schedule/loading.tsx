import { Skeleton } from '@mui/material'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { RouteSkeleton } from '@/components/common/RouteSkeleton'

// 遷移先の読み込み中に、すぐ画面に出す（#2084）。画面と同じ形にし、画面の中の Skeleton へ大きく切り替わらないようにする（SOCAIAGENT-810）
export default function Loading() {
  return (
    <RouteSkeleton
      label="選考スケジュールを読み込み中..."
      title="選考スケジュール"
      frameSx={{ minHeight: '100vh', bgcolor: 'background.default', p: { xs: 1.5, sm: 3 }, '& > *': { maxWidth: 900, mx: 'auto' } }}
    >
      {/* カレンダー（月の切り替え・曜日・6週）と、その月の予定の一覧 */}
      <Skeleton variant="rectangular" sx={{ borderRadius: 2, mb: 3, height: { xs: 400, sm: 560 } }} />
      <ListSkeleton rows={2} announce={false} />
    </RouteSkeleton>
  )
}

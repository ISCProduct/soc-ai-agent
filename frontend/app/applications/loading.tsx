import { ListSkeleton } from '@/components/common/ListSkeleton'
import { RouteSkeleton } from '@/components/common/RouteSkeleton'

// 遷移先の読み込み中に、すぐ画面に出す（#2084）。画面と同じ形にし、画面の中の Skeleton へ大きく切り替わらないようにする（SOCAIAGENT-810）
export default function Loading() {
  return (
    <RouteSkeleton label="選考管理を読み込み中..." title="選考管理" frameSx={{ maxWidth: 800, mx: 'auto', p: { xs: 2, sm: 3 } }}>
      <ListSkeleton rows={3} announce={false} />
    </RouteSkeleton>
  )
}

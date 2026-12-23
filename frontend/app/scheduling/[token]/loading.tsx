import { ListSkeleton } from '@/components/common/ListSkeleton'
import { RouteSkeleton } from '@/components/common/RouteSkeleton'

// 遷移先の読み込み中に、画面と同じ見出しと Skeleton を出す（#2084）
export default function Loading() {
  return (
    <RouteSkeleton label="面接の候補日時を読み込み中..." title="面接の日時を選ぶ" frameSx={{ maxWidth: 720, mx: 'auto', p: { xs: 2, sm: 3 } }}>
      <ListSkeleton rows={3} announce={false} />
    </RouteSkeleton>
  )
}

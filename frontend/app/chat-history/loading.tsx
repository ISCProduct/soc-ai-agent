import { Container } from '@mui/material'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { RouteSkeleton } from '@/components/common/RouteSkeleton'

// 遷移先の読み込み中に、すぐ画面に出す（#2084）。画面と同じ形にし、画面の中の Skeleton へ大きく切り替わらないようにする（SOCAIAGENT-810）
export default function Loading() {
  return (
    <Container maxWidth="md" sx={{ py: 4 }}>
      <RouteSkeleton label="チャット履歴を読み込み中..." title="チャット履歴" titleVariant="h4" back="text" frameSx={{}}>
        <ListSkeleton rows={4} announce={false} />
      </RouteSkeleton>
    </Container>
  )
}

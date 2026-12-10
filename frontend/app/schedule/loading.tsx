import { Box, Skeleton } from '@mui/material'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { RouteSkeleton } from '@/components/common/RouteSkeleton'
import { TOUCH_TARGET_MIN } from '@/lib/student-theme'
import { scheduleContentSx, scheduleFrameSx, scheduleMonthLayoutSx, scheduleUpcomingSx } from './layout-styles'

// 遷移先の読み込み中に、すぐ画面に出す（#2084）。画面と同じ形にし、画面の中の Skeleton へ大きく切り替わらないようにする（SOCAIAGENT-810）
export default function Loading() {
  return (
    <Box sx={scheduleFrameSx}>
      <RouteSkeleton
        label="選考スケジュールを読み込み中..."
        title="選考スケジュール"
        titleVariant="h4"
        back="text"
        frameSx={{ ...scheduleContentSx, '& > .MuiSkeleton-root': { height: TOUCH_TARGET_MIN, mb: 0.5 } }}
        headerSx={{ minHeight: TOUCH_TARGET_MIN, '& h1': { fontSize: { xs: '1.375rem', sm: '1.75rem' } } }}
      >
        <Box sx={scheduleUpcomingSx}>
          <Skeleton variant="text" width={100} height={30} sx={{ mb: { xs: 1, sm: 1.5 } }} />
          <ListSkeleton rows={1} announce={false} />
        </Box>
        <Box sx={scheduleMonthLayoutSx}>
          <Skeleton variant="rectangular" sx={{ height: { xs: 392, sm: 460, lg: 500 } }} />
          <ListSkeleton rows={2} announce={false} />
        </Box>
      </RouteSkeleton>
    </Box>
  )
}

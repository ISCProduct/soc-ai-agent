import dynamic from 'next/dynamic'
import { Typography } from '@mui/material'
import { EmptyText } from './cost-section'

const CostBarChart = dynamic(() => import('../cost-bar-chart'), {
  ssr: false,
  loading: () => (
    <Typography variant="body2" color="text.secondary" align="center" sx={{ py: 4 }}>
      グラフを読み込み中
    </Typography>
  ),
})

/** 空のグラフは取得中だけ読み込み表示にする。取得後は従来のグラフに空表示を任せる。 */
export function CostChart({
  data,
  labelKey,
  pending,
}: {
  data: Record<string, unknown>[]
  labelKey: 'date' | 'month'
  pending: boolean
}) {
  return pending && data.length === 0 ? (
    <EmptyText pending py={4} />
  ) : (
    <CostBarChart data={data} valueKey="total_cost_usd" labelKey={labelKey} />
  )
}

import { Box, Chip, LinearProgress, Typography } from '@mui/material'
import { formatNumber } from '@/lib/i18n/format'
import type { ModelRow } from '../cost-types'
import { PriceBasisBadge } from '../price-basis-badge'
import { EmptyText } from './cost-section'

export function ModelCostBreakdown({
  models,
  maxDailyModel,
  pending,
}: {
  models: ModelRow[]
  maxDailyModel: number
  pending: boolean
}) {
  if (models.length === 0) return <EmptyText pending={pending} />

  return (
    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1.5 }}>
      {models.map((row) => (
        <Box key={row.model}>
          <Box sx={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 1, mb: 0.5 }}>
            <Chip label={row.model} size="small" variant="outlined" />
            <PriceBasisBadge basis={row.price_basis} />
            <Typography variant="caption" color="text.secondary">
              {formatNumber(row.call_count)} calls / {formatNumber(row.total_tokens)} tokens
            </Typography>
          </Box>
          <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
            <LinearProgress
              variant="determinate"
              value={Math.min(100, (row.total_cost_usd / maxDailyModel) * 100)}
              aria-label={`${row.model} のコストの割合`}
              sx={{ flex: 1, height: 8, borderRadius: 4 }}
            />
            <Typography variant="body2" sx={{ width: 64, textAlign: 'right', fontVariantNumeric: 'tabular-nums' }}>
              ${row.total_cost_usd.toFixed(4)}
            </Typography>
          </Box>
        </Box>
      ))}
    </Box>
  )
}

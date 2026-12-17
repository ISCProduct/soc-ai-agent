import type { ReactNode } from 'react'
import { Box, Card, CardContent, Typography } from '@mui/material'
import { formatNumber } from '@/lib/i18n/format'
import type { aggregateCosts } from '../cost-aggregation'
import type { DayRange } from '../cost-types'
import { InterviewCapacityOrgs } from '../interview-capacity-orgs'

/** KPI の値の色。warning.main は白地でのコントラストが足りないので、黄は warning.dark にする */
const LEVEL_COLOR = {
  ok: 'success.main',
  warn: 'warning.dark',
  danger: 'error.main',
} as const

type Level = keyof typeof LEVEL_COLOR

function KpiCard({
  label,
  value,
  level,
  caption,
}: {
  label: string
  value: ReactNode
  level?: Level
  caption?: ReactNode
}) {
  return (
    <Card variant="outlined" sx={{ flex: 1, minWidth: 200 }}>
      <CardContent>
        <Typography variant="body2" color="text.secondary">
          {label}
        </Typography>
        <Typography
          component="p"
          sx={{ fontSize: '1.875rem', fontWeight: 700, mt: 0.5, color: level ? LEVEL_COLOR[level] : undefined }}
        >
          {value}
        </Typography>
        {caption ? (
          <Typography variant="caption" color="text.secondary" component="p" sx={{ mt: 0.5 }}>
            {caption}
          </Typography>
        ) : null}
      </CardContent>
    </Card>
  )
}

export function CostKpis({
  dailyDays,
  totals,
}: {
  dailyDays: DayRange
  totals: ReturnType<typeof aggregateCosts>
}) {
  const {
    monthCost,
    monthLevel,
    search,
    searchLevel,
    totalDailyCost,
    totalDailyCalls,
    realtimeMonthCost,
    realtimeActiveConnections,
    interviewCapacity,
  } = totals

  return (
    <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 2, mb: 3 }}>
      <KpiCard label="今月の合計コスト" value={`$${monthCost.toFixed(4)}`} level={monthLevel} />
      <KpiCard label={`過去${dailyDays}日合計コスト`} value={`$${totalDailyCost.toFixed(4)}`} />
      <KpiCard
        label={`過去${dailyDays}日 APIコール数`}
        value={formatNumber(totalDailyCalls)}
      />
      <KpiCard
        label="Realtime 今月コスト"
        value={`$${realtimeMonthCost.toFixed(4)}`}
        caption={`active: ${realtimeActiveConnections}`}
      />
      <KpiCard
        label="面接 同時数"
        value={
          interviewCapacity
            ? interviewCapacity.active < 0
              ? '不明'
              : formatNumber(interviewCapacity.active)
            : '-'
        }
        caption={
          interviewCapacity ? (
            <>
              上限: {interviewCapacity.limit > 0 ? interviewCapacity.limit : '無制限'}
              {interviewCapacity.org_limit && interviewCapacity.org_limit > 0
                ? `（学校ごと ${interviewCapacity.org_limit}）`
                : ''}
              <InterviewCapacityOrgs
                orgs={interviewCapacity.orgs}
                orgLimit={interviewCapacity.org_limit}
              />
            </>
          ) : undefined
        }
      />
      <KpiCard
        label="企業 Search 今月"
        value={
          <>
            {formatNumber(search?.count ?? 0)}
            <Box component="span" sx={{ fontSize: '1rem', color: 'text.secondary', fontWeight: 400 }}>
              {' '}/ {formatNumber(search?.limit ?? 2000)}
            </Box>
          </>
        }
        level={searchLevel}
        caption={`残 ${search?.remaining ?? '—'}${search?.enforce === false ? ' (observe)' : ''}`}
      />
    </Box>
  )
}

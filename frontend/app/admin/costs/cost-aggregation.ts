import type { DailyRow, RealtimeDailyRow, Summary } from './cost-types'

export function aggregateCosts(summary: Summary | null, daily: DailyRow[], realtimeDaily: RealtimeDailyRow[]) {
  const monthCost = summary?.current_month_cost_usd ?? 0
  const search = summary?.company_search

  return {
    monthCost,
    monthLevel: monthCost > 50 ? 'danger' : monthCost > 20 ? 'warn' : 'ok',
    search,
    searchLevel: search?.exceeded ? 'danger' : (search?.remaining ?? 1) < 200 ? 'warn' : 'ok',
    totalDailyCost: daily.reduce((total, row) => total + row.total_cost_usd, 0),
    totalDailyCalls: daily.reduce((total, row) => total + row.call_count, 0),
    maxDailyModel: summary?.model_breakdown?.[0]?.total_cost_usd ?? 0.0001,
    realtimeDailyCost: realtimeDaily.reduce((total, row) => total + row.total_cost_usd, 0),
    realtimeUsers: summary?.realtime?.user_breakdown ?? [],
  } as const
}

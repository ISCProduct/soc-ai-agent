import { aggregateCosts } from '@/app/admin/costs/cost-aggregation'
import type { DailyRow, RealtimeDailyRow } from '@/app/admin/costs/cost-types'

const daily: DailyRow[] = [
  { date: '2026-12-08', total_cost_usd: 1.25, total_tokens: 90, call_count: 5 },
  { date: '2026-12-15', total_cost_usd: 2.5, total_tokens: 120, call_count: 8 },
]

const realtime: RealtimeDailyRow[] = daily.map((row) => ({
  date: row.date,
  total_cost_usd: row.total_cost_usd / 2,
  total_duration_seconds: 60,
  session_count: 1,
  user_count: 1,
  total_input_audio_tokens: 0,
  total_output_audio_tokens: 0,
  total_input_text_tokens: 0,
  total_output_text_tokens: 0,
}))

describe('コスト画面の取得済みデータの集計', () => {
  it.each([
    { range: '0件', start: 2, cost: 0, calls: 0, realtimeCost: 0 },
    { range: '短い期間の1日分', start: 1, cost: 2.5, calls: 8, realtimeCost: 1.25 },
    { range: '長い期間の2日分', start: 0, cost: 3.75, calls: 13, realtimeCost: 1.875 },
  ])('$range の合計を算出する', ({ start, cost, calls, realtimeCost }) => {
    expect(aggregateCosts(null, daily.slice(start), realtime.slice(start))).toMatchObject({
      totalDailyCost: cost,
      totalDailyCalls: calls,
      realtimeDailyCost: realtimeCost,
    })
  })

  it('サマリーが未取得でも表示用の既定値を返す', () => {
    expect(aggregateCosts(null, [], [])).toMatchObject({
      monthCost: 0,
      maxDailyModel: 0.0001,
      realtimeUsers: [],
    })
  })
})

import { useEffect, useState } from 'react'
import type { BreakdownAxis, BreakdownRow, DailyRow, DayRange, MonthlyRow, RealtimeDailyRow, Summary } from '../cost-types'

type CostData = {
  summary: Summary | null
  daily: DailyRow[]
  monthly: MonthlyRow[]
  realtimeDaily: RealtimeDailyRow[]
  breakdown: BreakdownRow[]
}

const EMPTY_DATA: CostData = { summary: null, daily: [], monthly: [], realtimeDaily: [], breakdown: [] }

async function readCostJson(res: Response): Promise<Record<string, unknown>> {
  const text = await res.text()
  if (!text.trim()) {
    throw new Error(
      res.ok ? 'サーバーから空の応答が返りました' : `コストの取得に失敗しました (${res.status})`,
    )
  }
  try {
    return JSON.parse(text) as Record<string, unknown>
  } catch {
    throw new Error(`コストの取得に失敗しました (${res.status})`)
  }
}

function costErrorMessage(data: Record<string, unknown>): string {
  const err = data.error ?? data.message
  if (typeof err !== 'string' || !err) return ''
  // 空白だけの文言は、そのまま出すと文字の無い帯になる。失敗には変わりないので、決まった文言にする（SOCAIAGENT-812）
  return err.trim() || 'コストの取得に失敗しました'
}

export function useCostData(adminEmail: string, dailyDays: DayRange, breakdownAxis: BreakdownAxis) {
  const [data, setData] = useState(EMPTY_DATA)
  const [loading, setLoading] = useState(false)
  const [loadedOnce, setLoadedOnce] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (!adminEmail) return

    // 条件を続けて変えたとき、古い要求の応答で表示を上書きしないよう、前の要求は中断して結果を捨てる（SOCAIAGENT-1079）
    const controller = new AbortController()
    const { signal } = controller
    const options = { headers: { 'X-Admin-Email': adminEmail }, signal }

    async function fetchCosts() {
      setLoading(true)
      setError('')
      try {
        const responses = await Promise.all([
          fetch('/api/admin/costs', options),
          fetch(`/api/admin/costs/daily?days=${dailyDays}`, options),
          fetch('/api/admin/costs/monthly?months=12', options),
          fetch(`/api/admin/costs/breakdown?by=${breakdownAxis}&days=${dailyDays}`, options),
        ])
        const [sumData, dailyData, monthlyData, breakdownData] = await Promise.all(responses.map(readCostJson))
        if (signal.aborted) return
        const failure =
          costErrorMessage(sumData) ||
          costErrorMessage(dailyData) ||
          costErrorMessage(monthlyData) ||
          costErrorMessage(breakdownData)
        if (failure) {
          setError(failure)
          return
        }
        setData({
          summary: sumData as Summary,
          daily: (dailyData.daily as DailyRow[] | undefined) ?? [],
          monthly: (monthlyData.monthly as MonthlyRow[] | undefined) ?? [],
          realtimeDaily: (dailyData.realtime_daily as RealtimeDailyRow[] | undefined) ?? [],
          breakdown: (breakdownData.breakdown as BreakdownRow[] | undefined) ?? [],
        })
      } catch (e: unknown) {
        if (signal.aborted) return
        setError(e instanceof Error ? e.message : '取得に失敗しました')
      } finally {
        if (!signal.aborted) {
          setLoading(false)
          setLoadedOnce(true)
        }
      }
    }

    void fetchCosts()
    return () => controller.abort()
  }, [adminEmail, dailyDays, breakdownAxis])

  return {
    ...data,
    loading,
    // 初回の完了前と再取得中は、空の欄に読み込み表示を出す。
    pending: !loadedOnce || loading,
    error,
    clearError: () => setError(''),
  }
}

'use client'

import { useCallback, useEffect, useState } from 'react'
import { formatNumber } from '@/lib/i18n/format'
import Link from 'next/link'
import dynamic from 'next/dynamic'
import { ArrowLeft, Info } from 'lucide-react'
import { authService } from '@/lib/auth'
import { useRequirePlatformAdmin } from '@/lib/admin/use-require-platform-admin'
import { cn } from '@/lib/utils'
import { AIBudgetSettings } from '@/components/admin/AIBudgetSettings'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { PriceBasisBadge, type PriceBasis } from './price-basis-badge'
import { Progress } from '@/components/ui/progress'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'

import { InterviewCapacityOrgs, type InterviewCapacityOrg } from './interview-capacity-orgs'

type DailyRow = {
  date: string
  total_cost_usd: number
  total_tokens: number
  call_count: number
}

type MonthlyRow = {
  month: string
  total_cost_usd: number
  total_tokens: number
  call_count: number
}

type ModelRow = {
  model: string
  total_cost_usd: number
  total_tokens: number
  call_count: number
  /** 単価の根拠（#2004）。金額が0の行には付かない */
  price_basis?: PriceBasis
}

// #1294: 機能別・プロバイダ別・モデル別・組織別の内訳
type BreakdownRow = {
  key: string
  total_cost_usd: number
  total_tokens: number
  call_count: number
  avg_latency_ms: number
  cache_hit_count: number
}

const BREAKDOWN_AXES = [
  { value: 'feature', label: '機能別' },
  { value: 'provider', label: '推論先別' },
  { value: 'model', label: 'モデル別' },
  { value: 'organization', label: '学校/企業別' },
] as const

type BreakdownAxis = (typeof BREAKDOWN_AXES)[number]['value']

type Summary = {
  current_month_cost_usd: number
  model_breakdown: ModelRow[]
  company_search?: {
    month: string
    count: number
    limit: number
    remaining: number
    enforce: boolean
    exceeded: boolean
  }
  realtime?: {
    current_month_cost_usd: number
    active_connections: number
    user_breakdown: RealtimeUserRow[]
  }
  /** 面接の全体同時数（active=-1 は取得失敗、limit<=0 は無制限） */
  interview_capacity?: {
    active: number
    limit: number
    /** 学校単位の上限（0 以下は学校単位では制限しない） */
    org_limit?: number
    /** 学校別の現在数（多い順、上位N校） */
    orgs?: InterviewCapacityOrg[]
  }
}

type RealtimeDailyRow = {
  date: string
  total_cost_usd: number
  total_duration_seconds: number
  session_count: number
  user_count: number
  total_input_audio_tokens: number
  total_output_audio_tokens: number
  total_input_text_tokens: number
  total_output_text_tokens: number
}

type RealtimeUserRow = {
  user_id: number
  total_cost_usd: number
  total_duration_seconds: number
  session_count: number
  total_input_audio_tokens: number
  total_output_audio_tokens: number
  total_input_text_tokens: number
  total_output_text_tokens: number
}

const DAY_RANGES = [7, 30, 90] as const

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

function Spinner({ className }: { className?: string }) {
  return (
    <div
      className={cn(
        'size-4 animate-spin rounded-full border-2 border-current border-t-transparent',
        className,
      )}
    />
  )
}

function KpiCard({
  label,
  value,
  valueClassName,
  caption,
}: {
  label: string
  value: React.ReactNode
  valueClassName?: string
  caption?: React.ReactNode
}) {
  return (
    <Card className="flex-1 min-w-[200px]">
      <CardContent className="px-6">
        <p className="text-sm text-muted-foreground">{label}</p>
        <p className={cn('text-3xl font-bold mt-1', valueClassName)}>{value}</p>
        {caption ? <p className="text-xs text-muted-foreground mt-1">{caption}</p> : null}
      </CardContent>
    </Card>
  )
}

/**
 * 表が0件のときの1行。読み込み中は「読み込み中」、読み込み終わって0件のときだけ「データなし」を出す。
 * 以前は読み込み中も「データなし」で、空なのか読み込み中なのか見分けられなかった（SOCAIAGENT-811）。
 */
function EmptyRow({ colSpan, pending }: { colSpan: number; pending: boolean }) {
  return (
    <TableRow>
      <TableCell colSpan={colSpan} className="text-center text-muted-foreground py-6">
        {pending ? '読み込み中' : 'データなし'}
      </TableCell>
    </TableRow>
  )
}

/** 表ではない欄（内訳・グラフ）の0件のときの文。EmptyRow と同じ使い分け。 */
function EmptyText({ pending, className = 'py-6' }: { pending: boolean; className?: string }) {
  return <p className={cn('text-center text-muted-foreground', className)}>{pending ? '読み込み中' : 'データなし'}</p>
}

const CostBarChart = dynamic(() => import('./cost-bar-chart'), {
  ssr: false,
  loading: () => (
    <p className="text-center text-sm text-muted-foreground py-8">グラフを読み込み中</p>
  ),
})

export default function PageContent() {
  const platformReady = useRequirePlatformAdmin()
  const [adminEmail, setAdminEmail] = useState('')
  const [summary, setSummary] = useState<Summary | null>(null)
  const [daily, setDaily] = useState<DailyRow[]>([])
  const [monthly, setMonthly] = useState<MonthlyRow[]>([])
  const [realtimeDaily, setRealtimeDaily] = useState<RealtimeDailyRow[]>([])
  const [dailyDays, setDailyDays] = useState<(typeof DAY_RANGES)[number]>(30)
  const [breakdownAxis, setBreakdownAxis] = useState<BreakdownAxis>('feature')
  const [breakdown, setBreakdown] = useState<BreakdownRow[]>([])
  const [loading, setLoading] = useState(false)
  // 一度でも取得を終えたか（成功・失敗とも）。終える前の0件は「データなし」ではなく「読み込み中」にする
  const [loadedOnce, setLoadedOnce] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    const user = authService.getStoredUser()
    if (!user?.is_admin) {
      window.location.href = '/'
      return
    }
    setAdminEmail(user.email)
  }, [])

  const fetchAll = useCallback(async () => {
    if (!adminEmail) return
    setLoading(true)
    setError('')
    const h = { 'X-Admin-Email': adminEmail }
    try {
      const [sumRes, dailyRes, monthlyRes, breakdownRes] = await Promise.all([
        fetch('/api/admin/costs', { headers: h }),
        fetch(`/api/admin/costs/daily?days=${dailyDays}`, { headers: h }),
        fetch('/api/admin/costs/monthly?months=12', { headers: h }),
        fetch(`/api/admin/costs/breakdown?by=${breakdownAxis}&days=${dailyDays}`, { headers: h }),
      ])
      const [sumData, dailyData, monthlyData, breakdownData] = await Promise.all([
        readCostJson(sumRes),
        readCostJson(dailyRes),
        readCostJson(monthlyRes),
        readCostJson(breakdownRes),
      ])
      const fail =
        costErrorMessage(sumData) ||
        costErrorMessage(dailyData) ||
        costErrorMessage(monthlyData) ||
        costErrorMessage(breakdownData)
      if (fail) {
        setError(fail)
        return
      }
      setSummary(sumData as Summary)
      setDaily((dailyData.daily as DailyRow[] | undefined) ?? [])
      setMonthly((monthlyData.monthly as MonthlyRow[] | undefined) ?? [])
      setRealtimeDaily((dailyData.realtime_daily as RealtimeDailyRow[] | undefined) ?? [])
      setBreakdown((breakdownData.breakdown as BreakdownRow[] | undefined) ?? [])
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : '取得に失敗しました')
    } finally {
      setLoading(false)
      setLoadedOnce(true)
    }
  }, [adminEmail, dailyDays, breakdownAxis])

  useEffect(() => {
    if (!platformReady) return
    fetchAll()
  }, [platformReady, fetchAll])

  // フック呼び出し順を変えないため、ガードは全フックの後に置く
  if (!platformReady) return null

  const totalDailyCost = daily.reduce((s, r) => s + r.total_cost_usd, 0)
  const maxDailyModel = summary?.model_breakdown?.[0]?.total_cost_usd ?? 0.0001
  const realtimeDailyCost = realtimeDaily.reduce((s, r) => s + r.total_cost_usd, 0)
  const realtimeUsers = summary?.realtime?.user_breakdown ?? []
  // 0件の欄に「読み込み中」を出すか。取得を一度も終えていないか、取り直している間
  const pending = !loadedOnce || loading
  /** グラフ。0件で読み込み中なら、グラフの部品（0件だと「データなし」を出す）の代わりに「読み込み中」を出す */
  const chart = (data: Record<string, unknown>[], labelKey: string) =>
    pending && data.length === 0 ? (
      <EmptyText pending className="text-sm py-8" />
    ) : (
      <CostBarChart data={data} valueKey="total_cost_usd" labelKey={labelKey} />
    )

  return (
    <div className="max-w-[1100px] mx-auto w-full p-4 sm:p-6 md:p-8">
      <div className="flex flex-col sm:flex-row sm:items-start justify-between gap-2 mb-6">
        <div className="flex items-center gap-1.5">
          <Link
            href="/admin"
            aria-label="戻る"
            className="inline-flex size-8 items-center justify-center rounded-md hover:bg-accent text-foreground"
          >
            <ArrowLeft className="size-5" />
          </Link>
          <h1 className="text-2xl font-bold tracking-tight">APIコストモニタリング</h1>
        </div>
        {loading && <Spinner className="text-muted-foreground mt-1" />}
      </div>

      {error && (
        <div className="mb-4 rounded-md border border-destructive/30 bg-destructive/10 px-4 py-3 text-sm text-destructive flex items-center justify-between">
          <span>{error}</span>
          <button type="button" onClick={() => setError('')} className="text-xs underline">
            閉じる
          </button>
        </div>
      )}

      <AIBudgetSettings />

      {/* KPI Cards */}
      <div className="flex flex-wrap gap-4 mb-6">
        <KpiCard
          label="今月の合計コスト"
          value={`$${(summary?.current_month_cost_usd ?? 0).toFixed(4)}`}
          valueClassName={
            (summary?.current_month_cost_usd ?? 0) > 50
              ? 'text-destructive'
              : (summary?.current_month_cost_usd ?? 0) > 20
                ? 'text-amber-600'
                : 'text-emerald-600'
          }
        />
        <KpiCard label={`過去${dailyDays}日合計コスト`} value={`$${totalDailyCost.toFixed(4)}`} />
        <KpiCard
          label={`過去${dailyDays}日 APIコール数`}
          value={formatNumber(daily.reduce((s, r) => s + r.call_count, 0))}
        />
        <KpiCard
          label="Realtime 今月コスト"
          value={`$${(summary?.realtime?.current_month_cost_usd ?? 0).toFixed(4)}`}
          caption={`active: ${summary?.realtime?.active_connections ?? 0}`}
        />
        <KpiCard
          label="面接 同時数"
          value={
            summary?.interview_capacity
              ? summary.interview_capacity.active < 0
                ? '不明'
                : formatNumber(summary.interview_capacity.active)
              : '-'
          }
          caption={
            summary?.interview_capacity ? (
              <>
                上限: {summary.interview_capacity.limit > 0 ? summary.interview_capacity.limit : '無制限'}
                {summary.interview_capacity.org_limit && summary.interview_capacity.org_limit > 0
                  ? `（学校ごと ${summary.interview_capacity.org_limit}）`
                  : ''}
                <InterviewCapacityOrgs
                  orgs={summary.interview_capacity.orgs}
                  orgLimit={summary.interview_capacity.org_limit}
                />
              </>
            ) : undefined
          }
        />
        <KpiCard
          label="企業 Search 今月"
          value={
            <>
              {formatNumber(summary?.company_search?.count ?? 0)}
              <span className="text-base text-muted-foreground font-normal">
                {' '}/ {formatNumber(summary?.company_search?.limit ?? 2000)}
              </span>
            </>
          }
          valueClassName={
            summary?.company_search?.exceeded
              ? 'text-destructive'
              : (summary?.company_search?.remaining ?? 1) < 200
                ? 'text-amber-600'
                : 'text-emerald-600'
          }
          caption={`残 ${summary?.company_search?.remaining ?? '—'}${summary?.company_search?.enforce === false ? ' (observe)' : ''}`}
        />
      </div>

      {/* Daily cost chart */}
      <Card className="mb-6">
        <CardHeader className="flex-row items-center justify-between space-y-0">
          <CardTitle className="text-base">日次コスト推移</CardTitle>
          <div className="inline-flex rounded-md border p-0.5">
            {DAY_RANGES.map((d) => (
              <button
                key={d}
                type="button"
                onClick={() => setDailyDays(d)}
                className={cn(
                  'px-3 py-1 text-xs rounded-sm font-medium transition-colors',
                  dailyDays === d
                    ? 'bg-primary text-primary-foreground'
                    : 'text-muted-foreground hover:bg-accent',
                )}
              >
                {d}日
              </button>
            ))}
          </div>
        </CardHeader>
        <CardContent>
          {chart(daily, 'date')}
          <div className="mt-4 max-h-[300px] overflow-y-auto rounded-md border">
            <Table>
              <TableHeader className="sticky top-0 bg-muted/80 backdrop-blur">
                <TableRow>
                  <TableHead>日付</TableHead>
                  <TableHead className="text-right">コスト (USD)</TableHead>
                  <TableHead className="text-right">トークン数</TableHead>
                  <TableHead className="text-right">コール数</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {[...daily].reverse().map((row) => (
                  <TableRow key={row.date}>
                    <TableCell>{row.date}</TableCell>
                    <TableCell className="text-right">${row.total_cost_usd.toFixed(6)}</TableCell>
                    <TableCell className="text-right">{formatNumber(row.total_tokens)}</TableCell>
                    <TableCell className="text-right">{formatNumber(row.call_count)}</TableCell>
                  </TableRow>
                ))}
                {daily.length === 0 && <EmptyRow colSpan={4} pending={pending} />}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      {/* Monthly chart */}
      <Card className="mb-6">
        <CardHeader>
          <CardTitle className="text-base">月次コスト推移（過去12ヶ月）</CardTitle>
        </CardHeader>
        <CardContent>
          {chart(monthly, 'month')}
          <div className="mt-4 overflow-y-auto rounded-md border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>月</TableHead>
                  <TableHead className="text-right">コスト (USD)</TableHead>
                  <TableHead className="text-right">トークン数</TableHead>
                  <TableHead className="text-right">コール数</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {[...monthly].reverse().map((row) => (
                  <TableRow key={row.month}>
                    <TableCell>{row.month}</TableCell>
                    <TableCell className="text-right">${row.total_cost_usd.toFixed(4)}</TableCell>
                    <TableCell className="text-right">{formatNumber(row.total_tokens)}</TableCell>
                    <TableCell className="text-right">{formatNumber(row.call_count)}</TableCell>
                  </TableRow>
                ))}
                {monthly.length === 0 && <EmptyRow colSpan={4} pending={pending} />}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      {/* Realtime usage */}
      <Card className="mb-6">
        <CardHeader>
          <CardTitle className="text-base flex items-center gap-1.5">
            Realtime 利用状況
            <span
              title="コスト計算方法: トークン使用量が記録されている場合はトークンベース（音声入力 $100/1M・出力 $200/1M、テキスト入力 $5/1M・出力 $15/1M）、記録がない場合は時間ベース（INTERVIEW_COST_PER_MIN_USD × 利用分数）で算出します。"
              className="text-muted-foreground cursor-help"
            >
              <Info className="size-4" />
            </span>
          </CardTitle>
          <p className="text-sm text-muted-foreground">
            過去{dailyDays}日合計: ${realtimeDailyCost.toFixed(4)}
          </p>
        </CardHeader>
        <CardContent>
          {chart(realtimeDaily, 'date')}
          <div className="mt-4 max-h-[280px] overflow-y-auto rounded-md border">
            <Table>
              <TableHeader className="sticky top-0 bg-muted/80 backdrop-blur">
                <TableRow>
                  <TableHead>日付</TableHead>
                  <TableHead className="text-right">コスト (USD)</TableHead>
                  <TableHead className="text-right">時間 (分)</TableHead>
                  <TableHead className="text-right">セッション数</TableHead>
                  <TableHead className="text-right">利用ユーザー数</TableHead>
                  <TableHead className="text-right">音声入力 (tok)</TableHead>
                  <TableHead className="text-right">音声出力 (tok)</TableHead>
                  <TableHead className="text-right">テキスト入力 (tok)</TableHead>
                  <TableHead className="text-right">テキスト出力 (tok)</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {[...realtimeDaily].reverse().map((row) => (
                  <TableRow key={row.date}>
                    <TableCell>{row.date}</TableCell>
                    <TableCell className="text-right">${row.total_cost_usd.toFixed(4)}</TableCell>
                    <TableCell className="text-right">{(row.total_duration_seconds / 60).toFixed(1)}</TableCell>
                    <TableCell className="text-right">{formatNumber(row.session_count)}</TableCell>
                    <TableCell className="text-right">{formatNumber(row.user_count)}</TableCell>
                    <TableCell className="text-right">{formatNumber(row.total_input_audio_tokens ?? 0)}</TableCell>
                    <TableCell className="text-right">{formatNumber(row.total_output_audio_tokens ?? 0)}</TableCell>
                    <TableCell className="text-right">{formatNumber(row.total_input_text_tokens ?? 0)}</TableCell>
                    <TableCell className="text-right">{formatNumber(row.total_output_text_tokens ?? 0)}</TableCell>
                  </TableRow>
                ))}
                {realtimeDaily.length === 0 && <EmptyRow colSpan={9} pending={pending} />}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      {/* Realtime users */}
      <Card className="mb-6">
        <CardHeader>
          <CardTitle className="text-base">Realtime ユーザー別利用（過去30日）</CardTitle>
        </CardHeader>
        <CardContent>
          <div className="overflow-y-auto rounded-md border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>User ID</TableHead>
                  <TableHead className="text-right">コスト (USD)</TableHead>
                  <TableHead className="text-right">時間 (分)</TableHead>
                  <TableHead className="text-right">セッション数</TableHead>
                  <TableHead className="text-right">音声入力 (tok)</TableHead>
                  <TableHead className="text-right">音声出力 (tok)</TableHead>
                  <TableHead className="text-right">テキスト入力 (tok)</TableHead>
                  <TableHead className="text-right">テキスト出力 (tok)</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {realtimeUsers.map((row) => (
                  <TableRow key={row.user_id}>
                    <TableCell>{row.user_id}</TableCell>
                    <TableCell className="text-right">${row.total_cost_usd.toFixed(4)}</TableCell>
                    <TableCell className="text-right">{(row.total_duration_seconds / 60).toFixed(1)}</TableCell>
                    <TableCell className="text-right">{formatNumber(row.session_count)}</TableCell>
                    <TableCell className="text-right">{formatNumber(row.total_input_audio_tokens ?? 0)}</TableCell>
                    <TableCell className="text-right">{formatNumber(row.total_output_audio_tokens ?? 0)}</TableCell>
                    <TableCell className="text-right">{formatNumber(row.total_input_text_tokens ?? 0)}</TableCell>
                    <TableCell className="text-right">{formatNumber(row.total_output_text_tokens ?? 0)}</TableCell>
                  </TableRow>
                ))}
                {realtimeUsers.length === 0 && <EmptyRow colSpan={8} pending={pending} />}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      {/* 利用量の内訳（#1294）。ローカル推論はコスト0なので、件数とレイテンシで効果を見る */}
      <Card className="mb-6">
        <CardHeader>
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
            <CardTitle className="text-base">AI利用量の内訳（過去{dailyDays}日）</CardTitle>
            <div className="inline-flex rounded-md border p-0.5">
              {BREAKDOWN_AXES.map((axis) => (
                <button
                  key={axis.value}
                  type="button"
                  onClick={() => setBreakdownAxis(axis.value)}
                  className={cn(
                    'px-3 py-1 text-xs rounded-sm font-medium transition-colors',
                    breakdownAxis === axis.value
                      ? 'bg-primary text-primary-foreground'
                      : 'text-muted-foreground hover:bg-accent',
                  )}
                >
                  {axis.label}
                </button>
              ))}
            </div>
          </div>
        </CardHeader>
        <CardContent>
          {breakdown.length === 0 ? (
            <EmptyText pending={pending} />
          ) : (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{BREAKDOWN_AXES.find((a) => a.value === breakdownAxis)?.label}</TableHead>
                    <TableHead className="text-right">コスト (推定 USD)</TableHead>
                    <TableHead className="text-right">呼び出し数</TableHead>
                    <TableHead className="text-right">トークン数</TableHead>
                    <TableHead className="text-right">平均レイテンシ</TableHead>
                    <TableHead className="text-right">キャッシュヒット</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {breakdown.map((row) => (
                    <TableRow key={row.key}>
                      <TableCell>
                        <Badge variant="outline">{row.key}</Badge>
                      </TableCell>
                      <TableCell className="text-right tabular-nums">${row.total_cost_usd.toFixed(4)}</TableCell>
                      <TableCell className="text-right tabular-nums">{formatNumber(row.call_count)}</TableCell>
                      <TableCell className="text-right tabular-nums">{formatNumber(row.total_tokens)}</TableCell>
                      <TableCell className="text-right tabular-nums">
                        {formatNumber(Math.round(row.avg_latency_ms))} ms
                      </TableCell>
                      <TableCell className="text-right tabular-nums">{formatNumber(row.cache_hit_count)}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
              <p className="text-xs text-muted-foreground mt-3">
                コストは記録時の単価で計算した推定値です。実請求額とは一致しません。
                ローカル推論は $0 で記録されるため、件数とレイテンシで効果を見てください。
              </p>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Model breakdown */}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">モデル別コスト内訳（過去30日）</CardTitle>
        </CardHeader>
        <CardContent>
          {(summary?.model_breakdown ?? []).length === 0 ? (
            <EmptyText pending={pending} />
          ) : (
            <div className="flex flex-col gap-3">
              {(summary?.model_breakdown ?? []).map((row) => (
                <div key={row.model}>
                  <div className="flex items-center gap-2 mb-1">
                    <Badge variant="outline">{row.model}</Badge>
                    <PriceBasisBadge basis={row.price_basis} />
                    <span className="text-xs text-muted-foreground">
                      {formatNumber(row.call_count)} calls / {formatNumber(row.total_tokens)} tokens
                    </span>
                  </div>
                  <div className="flex items-center gap-2">
                    <Progress
                      value={Math.min(100, (row.total_cost_usd / maxDailyModel) * 100)}
                      className="flex-1"
                    />
                    <span className="text-sm w-16 text-right tabular-nums">
                      ${row.total_cost_usd.toFixed(4)}
                    </span>
                  </div>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  )
}

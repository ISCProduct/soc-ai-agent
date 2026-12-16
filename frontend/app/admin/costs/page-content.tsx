'use client'

import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { formatNumber } from '@/lib/i18n/format'
import Link from 'next/link'
import dynamic from 'next/dynamic'
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  IconButton,
  LinearProgress,
  TableBody,
  TableCell,
  TableHead,
  TableRow,
  ToggleButton,
  ToggleButtonGroup,
  Tooltip,
  Typography,
} from '@mui/material'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import InfoOutlinedIcon from '@mui/icons-material/InfoOutlined'
import { authService } from '@/lib/auth'
import { useRequirePlatformAdmin } from '@/lib/admin/use-require-platform-admin'
import { AIBudgetSettings } from '@/components/admin/AIBudgetSettings'
import { AdminTableWrapper } from '@/components/admin/AdminTableWrapper'
import { PriceBasisBadge, type PriceBasis } from './price-basis-badge'

// この画面は以前 shadcn/ui（radix + Tailwind）で作っていた。他の管理画面と同じ MUI にそろえた（SOCAIAGENT-532）。

import { InterviewCapacityOrgs, type InterviewCapacityOrg } from './interview-capacity-orgs'
import { PageLoading } from '@/components/common/PageLoading'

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

/** KPI の値の色。warning.main は白地でのコントラストが足りないので、黄は warning.dark にする */
const LEVEL_COLOR = {
  ok: 'success.main',
  warn: 'warning.dark',
  danger: 'error.main',
} as const

type Level = keyof typeof LEVEL_COLOR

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

/** カードの見出しと、右側に置く操作（期間・軸の切り替え） */
function SectionCard({
  title,
  subtitle,
  action,
  children,
  last = false,
}: {
  title: ReactNode
  subtitle?: ReactNode
  action?: ReactNode
  children: ReactNode
  last?: boolean
}) {
  return (
    <Card variant="outlined" sx={{ mb: last ? 0 : 3 }}>
      <CardContent>
        <Box
          sx={{
            display: 'flex',
            flexDirection: { xs: 'column', sm: 'row' },
            alignItems: { sm: 'center' },
            justifyContent: 'space-between',
            gap: 1,
            mb: 2,
          }}
        >
          <Box>
            <Typography variant="subtitle1" component="h2" fontWeight={700} sx={{ display: 'flex', alignItems: 'center', gap: 0.5 }}>
              {title}
            </Typography>
            {subtitle ? (
              <Typography variant="body2" color="text.secondary">
                {subtitle}
              </Typography>
            ) : null}
          </Box>
          {action}
        </Box>
        {children}
      </CardContent>
    </Card>
  )
}

/** 期間・内訳の軸の切り替え。押されている方は aria-pressed で分かる */
function Segmented<T extends string | number>({
  value,
  options,
  onChange,
  label,
}: {
  value: T
  options: readonly { value: T; label: string }[]
  onChange: (value: T) => void
  label: string
}) {
  return (
    <ToggleButtonGroup
      exclusive
      size="small"
      color="primary"
      value={value}
      aria-label={label}
      // 押されているボタンをもう一度押すと null が来る。選択を外さない
      onChange={(_e, next: T | null) => {
        if (next !== null) onChange(next)
      }}
    >
      {options.map((o) => (
        <ToggleButton key={String(o.value)} value={o.value} sx={{ px: 1.5, py: 0.5 }}>
          {o.label}
        </ToggleButton>
      ))}
    </ToggleButtonGroup>
  )
}

/** 数値の列（右寄せ・桁をそろえる） */
function Num({ children }: { children: ReactNode }) {
  return (
    <TableCell align="right" sx={{ fontVariantNumeric: 'tabular-nums' }}>
      {children}
    </TableCell>
  )
}

function NumHead({ children }: { children: ReactNode }) {
  return <TableCell align="right">{children}</TableCell>
}

/**
 * 表が0件のときの1行。読み込み中は「読み込み中」、読み込み終わって0件のときだけ「データなし」を出す。
 * 以前は読み込み中も「データなし」で、空なのか読み込み中なのか見分けられなかった（SOCAIAGENT-811）。
 */
function EmptyRow({ colSpan, pending }: { colSpan: number; pending: boolean }) {
  return (
    <TableRow>
      <TableCell colSpan={colSpan} align="center" sx={{ color: 'text.secondary', py: 3 }}>
        {pending ? '読み込み中' : 'データなし'}
      </TableCell>
    </TableRow>
  )
}

/** 表ではない欄（内訳・グラフ）の0件のときの文。EmptyRow と同じ使い分け。 */
function EmptyText({ pending, py = 3 }: { pending: boolean; py?: number }) {
  return (
    <Typography variant="body2" color="text.secondary" align="center" sx={{ py }}>
      {pending ? '読み込み中' : 'データなし'}
    </Typography>
  )
}

const CostBarChart = dynamic(() => import('./cost-bar-chart'), {
  ssr: false,
  loading: () => (
    <Typography variant="body2" color="text.secondary" align="center" sx={{ py: 4 }}>
      グラフを読み込み中
    </Typography>
  ),
})

/** 縦に長い表は、この高さで中だけスクロールし、見出しの行は上に止める */
const scrollTable = (maxHeight?: number) => ({
  tableProps: { size: 'small' as const, stickyHeader: maxHeight !== undefined },
  containerProps: {
    sx: { mt: 2, maxHeight, border: 1, borderColor: 'divider', borderRadius: 1 },
  },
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
      <EmptyText pending py={4} />
    ) : (
      <CostBarChart data={data} valueKey="total_cost_usd" labelKey={labelKey} />
    )

  const monthCost = summary?.current_month_cost_usd ?? 0
  const monthLevel: Level = monthCost > 50 ? 'danger' : monthCost > 20 ? 'warn' : 'ok'
  const search = summary?.company_search
  const searchLevel: Level = search?.exceeded ? 'danger' : (search?.remaining ?? 1) < 200 ? 'warn' : 'ok'
  const dayOptions = DAY_RANGES.map((d) => ({ value: d, label: `${d}日` }))

  return (
    <Box sx={{ maxWidth: 1100, mx: 'auto', width: '100%', p: { xs: 2, sm: 3, md: 4 } }}>
      <Box
        sx={{
          display: 'flex',
          flexDirection: { xs: 'column', sm: 'row' },
          alignItems: { sm: 'flex-start' },
          justifyContent: 'space-between',
          gap: 1,
          mb: 3,
        }}
      >
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5 }}>
          <IconButton component={Link} href="/admin" aria-label="戻る">
            <ArrowBackIcon />
          </IconButton>
          <Typography variant="h5" component="h1" fontWeight={700}>
            APIコストモニタリング
          </Typography>
        </Box>
        {loading && (
          <PageLoading
            message="コストを読み込み中"
            fullScreen={false}
            showBrand={false}
            spinnerSize={20}
            sx={{ flex: 'none', minHeight: 0, width: 'auto', flexDirection: 'row', alignSelf: 'flex-start', gap: 1 }}
          />
        )}
      </Box>

      {error && (
        <Alert
          severity="error"
          sx={{ mb: 2 }}
          action={
            <Button color="inherit" size="small" onClick={() => setError('')}>
              閉じる
            </Button>
          }
        >
          {error}
        </Alert>
      )}

      <AIBudgetSettings />

      {/* KPI Cards */}
      <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 2, mb: 3 }}>
        <KpiCard label="今月の合計コスト" value={`$${monthCost.toFixed(4)}`} level={monthLevel} />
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

      {/* Daily cost chart */}
      <SectionCard
        title="日次コスト推移"
        action={<Segmented label="集計の期間" value={dailyDays} options={dayOptions} onChange={setDailyDays} />}
      >
        {chart(daily, 'date')}
        <AdminTableWrapper {...scrollTable(300)}>
          <TableHead>
            <TableRow>
              <TableCell>日付</TableCell>
              <NumHead>コスト (USD)</NumHead>
              <NumHead>トークン数</NumHead>
              <NumHead>コール数</NumHead>
            </TableRow>
          </TableHead>
          <TableBody>
            {[...daily].reverse().map((row) => (
              <TableRow key={row.date}>
                <TableCell>{row.date}</TableCell>
                <Num>${row.total_cost_usd.toFixed(6)}</Num>
                <Num>{formatNumber(row.total_tokens)}</Num>
                <Num>{formatNumber(row.call_count)}</Num>
              </TableRow>
            ))}
            {daily.length === 0 && <EmptyRow colSpan={4} pending={pending} />}
          </TableBody>
        </AdminTableWrapper>
      </SectionCard>

      {/* Monthly chart */}
      <SectionCard title="月次コスト推移（過去12ヶ月）">
        {chart(monthly, 'month')}
        <AdminTableWrapper {...scrollTable()}>
          <TableHead>
            <TableRow>
              <TableCell>月</TableCell>
              <NumHead>コスト (USD)</NumHead>
              <NumHead>トークン数</NumHead>
              <NumHead>コール数</NumHead>
            </TableRow>
          </TableHead>
          <TableBody>
            {[...monthly].reverse().map((row) => (
              <TableRow key={row.month}>
                <TableCell>{row.month}</TableCell>
                <Num>${row.total_cost_usd.toFixed(4)}</Num>
                <Num>{formatNumber(row.total_tokens)}</Num>
                <Num>{formatNumber(row.call_count)}</Num>
              </TableRow>
            ))}
            {monthly.length === 0 && <EmptyRow colSpan={4} pending={pending} />}
          </TableBody>
        </AdminTableWrapper>
      </SectionCard>

      {/* Realtime usage */}
      <SectionCard
        title={
          <>
            Realtime 利用状況
            <Tooltip title="コスト計算方法: トークン使用量が記録されている場合はトークンベース（音声入力 $100/1M・出力 $200/1M、テキスト入力 $5/1M・出力 $15/1M）、記録がない場合は時間ベース（INTERVIEW_COST_PER_MIN_USD × 利用分数）で算出します。">
              <IconButton size="small" aria-label="Realtime のコストの計算方法">
                <InfoOutlinedIcon fontSize="small" />
              </IconButton>
            </Tooltip>
          </>
        }
        subtitle={`過去${dailyDays}日合計: $${realtimeDailyCost.toFixed(4)}`}
      >
        {chart(realtimeDaily, 'date')}
        <AdminTableWrapper {...scrollTable(280)}>
          <TableHead>
            <TableRow>
              <TableCell>日付</TableCell>
              <NumHead>コスト (USD)</NumHead>
              <NumHead>時間 (分)</NumHead>
              <NumHead>セッション数</NumHead>
              <NumHead>利用ユーザー数</NumHead>
              <NumHead>音声入力 (tok)</NumHead>
              <NumHead>音声出力 (tok)</NumHead>
              <NumHead>テキスト入力 (tok)</NumHead>
              <NumHead>テキスト出力 (tok)</NumHead>
            </TableRow>
          </TableHead>
          <TableBody>
            {[...realtimeDaily].reverse().map((row) => (
              <TableRow key={row.date}>
                <TableCell>{row.date}</TableCell>
                <Num>${row.total_cost_usd.toFixed(4)}</Num>
                <Num>{(row.total_duration_seconds / 60).toFixed(1)}</Num>
                <Num>{formatNumber(row.session_count)}</Num>
                <Num>{formatNumber(row.user_count)}</Num>
                <Num>{formatNumber(row.total_input_audio_tokens ?? 0)}</Num>
                <Num>{formatNumber(row.total_output_audio_tokens ?? 0)}</Num>
                <Num>{formatNumber(row.total_input_text_tokens ?? 0)}</Num>
                <Num>{formatNumber(row.total_output_text_tokens ?? 0)}</Num>
              </TableRow>
            ))}
            {realtimeDaily.length === 0 && <EmptyRow colSpan={9} pending={pending} />}
          </TableBody>
        </AdminTableWrapper>
      </SectionCard>

      {/* Realtime users */}
      <SectionCard title="Realtime ユーザー別利用（過去30日）">
        <AdminTableWrapper {...scrollTable()}>
          <TableHead>
            <TableRow>
              <TableCell>User ID</TableCell>
              <NumHead>コスト (USD)</NumHead>
              <NumHead>時間 (分)</NumHead>
              <NumHead>セッション数</NumHead>
              <NumHead>音声入力 (tok)</NumHead>
              <NumHead>音声出力 (tok)</NumHead>
              <NumHead>テキスト入力 (tok)</NumHead>
              <NumHead>テキスト出力 (tok)</NumHead>
            </TableRow>
          </TableHead>
          <TableBody>
            {realtimeUsers.map((row) => (
              <TableRow key={row.user_id}>
                <TableCell>{row.user_id}</TableCell>
                <Num>${row.total_cost_usd.toFixed(4)}</Num>
                <Num>{(row.total_duration_seconds / 60).toFixed(1)}</Num>
                <Num>{formatNumber(row.session_count)}</Num>
                <Num>{formatNumber(row.total_input_audio_tokens ?? 0)}</Num>
                <Num>{formatNumber(row.total_output_audio_tokens ?? 0)}</Num>
                <Num>{formatNumber(row.total_input_text_tokens ?? 0)}</Num>
                <Num>{formatNumber(row.total_output_text_tokens ?? 0)}</Num>
              </TableRow>
            ))}
            {realtimeUsers.length === 0 && <EmptyRow colSpan={8} pending={pending} />}
          </TableBody>
        </AdminTableWrapper>
      </SectionCard>

      {/* 利用量の内訳（#1294）。ローカル推論はコスト0なので、件数とレイテンシで効果を見る */}
      <SectionCard
        title={`AI利用量の内訳（過去${dailyDays}日）`}
        action={
          <Segmented
            label="内訳の軸"
            value={breakdownAxis}
            options={BREAKDOWN_AXES}
            onChange={setBreakdownAxis}
          />
        }
      >
        {breakdown.length === 0 ? (
          <EmptyText pending={pending} />
        ) : (
          <>
            <AdminTableWrapper>
              <TableHead>
                <TableRow>
                  <TableCell>{BREAKDOWN_AXES.find((a) => a.value === breakdownAxis)?.label}</TableCell>
                  <NumHead>コスト (推定 USD)</NumHead>
                  <NumHead>呼び出し数</NumHead>
                  <NumHead>トークン数</NumHead>
                  <NumHead>平均レイテンシ</NumHead>
                  <NumHead>キャッシュヒット</NumHead>
                </TableRow>
              </TableHead>
              <TableBody>
                {breakdown.map((row) => (
                  <TableRow key={row.key}>
                    <TableCell>
                      <Chip label={row.key} size="small" variant="outlined" />
                    </TableCell>
                    <Num>${row.total_cost_usd.toFixed(4)}</Num>
                    <Num>{formatNumber(row.call_count)}</Num>
                    <Num>{formatNumber(row.total_tokens)}</Num>
                    <Num>{formatNumber(Math.round(row.avg_latency_ms))} ms</Num>
                    <Num>{formatNumber(row.cache_hit_count)}</Num>
                  </TableRow>
                ))}
              </TableBody>
            </AdminTableWrapper>
            <Typography variant="caption" color="text.secondary" component="p" sx={{ mt: 1.5 }}>
              コストは記録時の単価で計算した推定値です。実請求額とは一致しません。
              ローカル推論は $0 で記録されるため、件数とレイテンシで効果を見てください。
            </Typography>
          </>
        )}
      </SectionCard>

      {/* Model breakdown */}
      <SectionCard title="モデル別コスト内訳（過去30日）" last>
        {(summary?.model_breakdown ?? []).length === 0 ? (
          <EmptyText pending={pending} />
        ) : (
          <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1.5 }}>
            {(summary?.model_breakdown ?? []).map((row) => (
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
        )}
      </SectionCard>
    </Box>
  )
}

import type { ReactNode } from 'react'
import { Chip, TableBody, TableCell, TableHead, TableRow, Typography } from '@mui/material'
import { AdminTableWrapper } from '@/components/admin/AdminTableWrapper'
import { formatNumber } from '@/lib/i18n/format'
import { BREAKDOWN_AXES, type BreakdownAxis, type BreakdownRow, type DailyRow, type MonthlyRow, type RealtimeDailyRow, type RealtimeUserRow } from '../cost-types'
import { EmptyText } from './cost-section'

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

/** 縦に長い表は、この高さで中だけスクロールし、見出しの行は上に止める */
const scrollTable = (maxHeight?: number) => ({
  tableProps: { size: 'small' as const, stickyHeader: maxHeight !== undefined },
  containerProps: {
    sx: { mt: 2, maxHeight, border: 1, borderColor: 'divider', borderRadius: 1 },
  },
})

export function DailyCostTable({ daily, pending }: { daily: DailyRow[]; pending: boolean }) {
  return (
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
  )
}

export function MonthlyCostTable({ monthly, pending }: { monthly: MonthlyRow[]; pending: boolean }) {
  return (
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
  )
}

export function RealtimeDailyCostTable({ realtimeDaily, pending }: { realtimeDaily: RealtimeDailyRow[]; pending: boolean }) {
  return (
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
  )
}

export function RealtimeUserCostTable({ realtimeUsers, pending }: { realtimeUsers: RealtimeUserRow[]; pending: boolean }) {
  return (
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
  )
}

export function BreakdownTable({
  breakdown,
  breakdownAxis,
  pending,
}: {
  breakdown: BreakdownRow[]
  breakdownAxis: BreakdownAxis
  pending: boolean
}) {
  if (breakdown.length === 0) return <EmptyText pending={pending} />

  return (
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
  )
}

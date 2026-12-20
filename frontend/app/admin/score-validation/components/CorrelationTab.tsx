'use client'

import { TableSkeletonRows } from '@/components/common/ListSkeleton'
import { useCallback, useEffect, useRef, useState } from 'react'
import {
  Box,
  Chip,
  Paper,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from '@mui/material'
import { correlationLabel, correlationColor, formatRate } from '@/lib/admin/score-validation'
import { ErrorState } from '@/components/common/ErrorState'
import type { CorrelationReport } from '../types'

export function CorrelationTab({ headers }: { headers: Record<string, string> }) {
  const [data, setData] = useState<CorrelationReport | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  // 失敗したときは、エラーの帯の再読み込みからもう一度呼ぶ（SOCAIAGENT-817）。
  // 応答は、最後に出した取得のものだけを使う。前の取得の応答が後から届いたときや、
  // タブを離れた（アンマウントした）後に届いたときは捨てる（SOCAIAGENT-839）
  const latestRequest = useRef(0)
  const load = useCallback(() => {
    const request = ++latestRequest.current
    const isLatest = () => request === latestRequest.current
    setError('')
    setLoading(true)
    fetch('/api/admin/score-validation/correlation', { headers })
      .then(r => { if (!r.ok) throw new Error(`HTTP ${r.status}`); return r.json() })
      .then(d => { if (isLatest()) setData(d) })
      .catch(() => { if (isLatest()) setError('相関データの取得に失敗しました') })
      .finally(() => { if (isLatest()) setLoading(false) })
  }, [headers])

  useEffect(() => {
    load()
    // 取得の条件が変わったときやアンマウントのときは、出していた取得の応答を捨てる
    return () => { latestRequest.current++ }
  }, [load])

  if (!loading && error) return <ErrorState title={error} description="時間をおいて、再読み込みしてください。" onRetry={load} />
  if (!loading && !data) return null

  const rows = data?.rows ?? []

  const isTop = (category: string) => data?.top_correlated.includes(category)
  const isLow = (category: string) => data?.low_correlated.includes(category)

  return (
    <Box>
      {data && !loading && (
        <Stack direction="row" justifyContent="space-between" alignItems="center" mb={2}>
          <Typography variant="subtitle2" color="text.secondary">
            総サンプル数: {data.total_samples}件
          </Typography>
        </Stack>
      )}
      <TableContainer component={Paper} elevation={0} variant="outlined">
        <Table size="small">
          <TableHead>
            <TableRow sx={{ bgcolor: '#f5f5f5' }}>
              <TableCell>カテゴリ</TableCell>
              <TableCell>スコア帯</TableCell>
              <TableCell>強度</TableCell>
              <TableCell align="right">件数</TableCell>
              <TableCell align="right">通過数</TableCell>
              <TableCell align="right">通過率</TableCell>
              <TableCell align="right">平均スコア</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {loading ? (
              <TableSkeletonRows rows={3} columns={7} rowHeight={38} label="相関データを読み込み中" />
            ) : rows.length === 0 ? (
              <TableRow>
                <TableCell colSpan={7} align="center" sx={{ py: 4, color: 'text.secondary' }}>
                  相関を計算できるデータがまだありません（選考結果とスコアの両方が記録されたユーザーが必要です）
                </TableCell>
              </TableRow>
            ) : rows.map((row, idx) => (
              <TableRow key={`${row.category}-${row.score_band}-${idx}`} hover>
                <TableCell><Typography fontWeight={500}>{row.category}</Typography></TableCell>
                <TableCell>{row.score_band}</TableCell>
                <TableCell>
                  {isTop(row.category) && (
                    <Chip label={correlationLabel(0.7)} size="small" sx={{ bgcolor: correlationColor(0.7) + '20', color: correlationColor(0.7) }} />
                  )}
                  {isLow(row.category) && (
                    <Chip label={correlationLabel(0)} size="small" sx={{ bgcolor: correlationColor(0) + '20', color: correlationColor(0) }} />
                  )}
                </TableCell>
                <TableCell align="right">{row.total_count}</TableCell>
                <TableCell align="right">{row.pass_count}</TableCell>
                <TableCell align="right">{formatRate(row.pass_rate)}</TableCell>
                <TableCell align="right">{row.avg_score.toFixed(2)}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </TableContainer>
    </Box>
  )
}

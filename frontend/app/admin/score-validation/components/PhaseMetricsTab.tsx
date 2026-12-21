'use client'

import { TableSkeletonRows } from '@/components/common/ListSkeleton'
import { useCallback, useEffect, useRef, useState } from 'react'
import {
  Box,
  Paper,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from '@mui/material'
import { formatRate } from '@/lib/admin/score-validation'
import { ErrorState } from '@/components/common/ErrorState'
import type { PhaseMetrics } from '../types'

export function PhaseMetricsTab({ headers }: { headers: Record<string, string> }) {
  const [data, setData] = useState<PhaseMetrics | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  // 失敗したときは、エラーの帯の再読み込みからもう一度呼ぶ（SOCAIAGENT-818）。
  // 応答は、最後に出した取得のものだけを使う。前の取得の応答が後から届いたときや、
  // タブを離れた（アンマウントした）後に届いたときは捨てる（SOCAIAGENT-839）
  const latestRequest = useRef(0)
  const load = useCallback(() => {
    const request = ++latestRequest.current
    const isLatest = () => request === latestRequest.current
    setError('')
    setLoading(true)
    fetch('/api/admin/score-validation/phase-metrics', { headers })
      .then(r => { if (!r.ok) throw new Error(`HTTP ${r.status}`); return r.json() })
      .then(d => { if (isLatest()) setData(d) })
      .catch(() => { if (isLatest()) setError('フェーズ別メトリクスの取得に失敗しました') })
      .finally(() => { if (isLatest()) setLoading(false) })
  }, [headers])

  useEffect(() => {
    load()
    // 取得の条件が変わったときやアンマウントのときは、出していた取得の応答を捨てる
    return () => { latestRequest.current++ }
  }, [load])

  if (!loading && error) return <ErrorState title={error} description="時間をおいて、再読み込みしてください。" onRetry={load} />
  if (!loading && !data) return null

  const phases = data?.phases ?? []

  return (
    <Box>
      {data && !loading && (
        <Typography variant="subtitle2" color="text.secondary" mb={2}>
          全体通過率: {formatRate(data.overall_pass_rate)}
        </Typography>
      )}
      <TableContainer component={Paper} elevation={0} variant="outlined">
        <Table size="small">
          <TableHead>
            <TableRow sx={{ bgcolor: '#f5f5f5' }}>
              <TableCell>フェーズ</TableCell>
              <TableCell align="right">セッション数</TableCell>
              <TableCell align="right">平均完了度</TableCell>
              <TableCell align="right">通過数</TableCell>
              <TableCell align="right">通過率</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {loading ? (
              <TableSkeletonRows rows={3} columns={5} rowHeight={38} label="フェーズ別の指標を読み込み中" />
            ) : phases.length === 0 ? (
              <TableRow>
                <TableCell colSpan={5} align="center" sx={{ py: 4, color: 'text.secondary' }}>
                  データがありません
                </TableCell>
              </TableRow>
            ) : phases.map(ph => (
              <TableRow key={ph.phase_name} hover>
                <TableCell><Typography fontWeight={500}>{ph.phase_name}</Typography></TableCell>
                <TableCell align="right">{ph.session_count}</TableCell>
                <TableCell align="right">{formatRate(ph.avg_completion)}</TableCell>
                <TableCell align="right">{ph.pass_count}</TableCell>
                <TableCell align="right">
                  <Typography fontWeight={700} color={ph.pass_rate >= 70 ? 'success.main' : ph.pass_rate >= 40 ? 'warning.main' : 'error.main'}>
                    {formatRate(ph.pass_rate)}
                  </Typography>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </TableContainer>
    </Box>
  )
}

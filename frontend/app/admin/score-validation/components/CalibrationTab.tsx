'use client'

import { useCallback, useEffect, useState } from 'react'
import { formatDateTime } from '@/lib/i18n/format'
import {
  Alert,
  Box,
  Button,
  Chip,
  CircularProgress,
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
import PlayArrowIcon from '@mui/icons-material/PlayArrow'
import { formatRate } from '@/lib/admin/score-validation'
import { ErrorState } from '@/components/common/ErrorState'
import type { CalibrationWeightRow } from '../types'
import { ListSkeleton } from '@/components/common/ListSkeleton'

export function CalibrationTab({ headers }: { headers: Record<string, string> }) {
  const [history, setHistory] = useState<CalibrationWeightRow[]>([])
  // 最初の描画から、取得が終わるまでは空の表示を出さない
  const [loading, setLoading] = useState(true)
  const [historyFailed, setHistoryFailed] = useState(false)
  const [running, setRunning] = useState(false)
  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')

  // 履歴の取得に失敗したときは、「実行履歴がありません」ではなくエラーと再読み込みを出す（SOCAIAGENT-816）。
  // 実行の失敗（error）とは分けて持つ
  const fetchHistory = useCallback(() => {
    setLoading(true)
    setHistoryFailed(false)
    fetch('/api/admin/score-validation/calibration/history', { headers })
      .then(r => { if (!r.ok) throw new Error(`HTTP ${r.status}`); return r.json() })
      .then(d => setHistory(d.history ?? []))
      .catch(() => setHistoryFailed(true))
      .finally(() => setLoading(false))
  }, [headers])

  useEffect(() => { fetchHistory() }, [fetchHistory])

  const handleRun = async () => {
    setRunning(true)
    setError('')
    setSuccess('')
    try {
      const res = await fetch('/api/admin/score-validation/calibration/run', {
        method: 'POST',
        headers,
      })
      if (!res.ok) {
        const d = await res.json()
        throw new Error(d?.error ?? d?.message ?? 'キャリブレーションの実行に失敗しました')
      }
      setSuccess('キャリブレーションを実行しました')
      fetchHistory()
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : 'キャリブレーションの実行に失敗しました')
    } finally {
      setRunning(false)
    }
  }

  // バックエンドはカテゴリ単位の行を返すため、バージョンごとにまとめて表示する
  const byVersion = new Map<number, CalibrationWeightRow[]>()
  for (const row of history) {
    const list = byVersion.get(row.version) ?? []
    list.push(row)
    byVersion.set(row.version, list)
  }
  const versions = [...byVersion.entries()].sort((a, b) => b[0] - a[0])

  return (
    <Box>
      {error && <Alert severity="error" onClose={() => setError('')} sx={{ mb: 2 }}>{error}</Alert>}
      {success && <Alert severity="success" onClose={() => setSuccess('')} sx={{ mb: 2 }}>{success}</Alert>}

      <Stack direction="row" justifyContent="flex-end" mb={2}>
        <Button
          variant="contained"
          color="warning"
          startIcon={running ? <CircularProgress size={16} color="inherit" /> : <PlayArrowIcon />}
          onClick={handleRun}
          disabled={running}
        >
          キャリブレーション実行
        </Button>
      </Stack>

      {loading ? (
        <ListSkeleton rows={3} rowHeight={64} label="キャリブレーション履歴を読み込み中" />
      ) : historyFailed ? (
        <ErrorState
          title="キャリブレーション履歴の取得に失敗しました"
          description="時間をおいて、再読み込みしてください。"
          onRetry={fetchHistory}
        />
      ) : versions.length === 0 ? (
        <Paper elevation={0} variant="outlined" sx={{ py: 4, textAlign: 'center', color: 'text.secondary' }}>
          実行履歴がありません
        </Paper>
      ) : (
        <Stack spacing={3}>
          {versions.map(([version, rows]) => {
            const isActive = rows.some(r => r.is_active)
            const createdAt = rows[0]?.created_at
            return (
              <Box key={version}>
                <Stack direction="row" spacing={1} alignItems="center" mb={1}>
                  <Typography variant="subtitle2" fontWeight={700}>バージョン {version}</Typography>
                  <Chip label={isActive ? '適用中' : '旧バージョン'} size="small" color={isActive ? 'primary' : 'default'} />
                  {createdAt && (
                    <Typography variant="body2" color="text.secondary">
                      {formatDateTime(createdAt)}
                    </Typography>
                  )}
                </Stack>
                <TableContainer component={Paper} elevation={0} variant="outlined">
                  <Table size="small">
                    <TableHead>
                      <TableRow sx={{ bgcolor: '#f5f5f5' }}>
                        <TableCell>カテゴリ</TableCell>
                        <TableCell align="right">重み</TableCell>
                        <TableCell align="right">通過率</TableCell>
                        <TableCell align="right">相関係数</TableCell>
                        <TableCell align="right">サンプル数</TableCell>
                      </TableRow>
                    </TableHead>
                    <TableBody>
                      {rows.map(r => (
                        <TableRow key={r.id} hover>
                          <TableCell><Typography fontWeight={500}>{r.category}</Typography></TableCell>
                          <TableCell align="right">{r.weight.toFixed(2)}</TableCell>
                          <TableCell align="right">{formatRate(r.pass_rate)}</TableCell>
                          <TableCell align="right">{r.correlation.toFixed(3)}</TableCell>
                          <TableCell align="right">{r.sample_count}</TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </TableContainer>
              </Box>
            )
          })}
        </Stack>
      )}
    </Box>
  )
}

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
import type { CalibrationWeightRow } from '../types'

export function CalibrationTab({ headers }: { headers: Record<string, string> }) {
  const [history, setHistory] = useState<CalibrationWeightRow[]>([])
  const [loading, setLoading] = useState(false)
  const [running, setRunning] = useState(false)
  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')

  const fetchHistory = useCallback(() => {
    setLoading(true)
    fetch('/api/admin/score-validation/calibration/history', { headers })
      .then(r => { if (!r.ok) throw new Error(`HTTP ${r.status}`); return r.json() })
      .then(d => setHistory(d.history ?? []))
      .catch(() => setError('キャリブレーション履歴の取得に失敗しました'))
      .finally(() => setLoading(false))
  }, [])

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
        <Box textAlign="center" py={6}><CircularProgress /></Box>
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

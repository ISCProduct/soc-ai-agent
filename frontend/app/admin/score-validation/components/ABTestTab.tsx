'use client'

import { TableSkeletonRows } from '@/components/common/ListSkeleton'
import { useCallback, useEffect, useState } from 'react'
import { formatDate } from '@/lib/i18n/format'
import {
  Alert,
  Box,
  Button,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Paper,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  Typography,
} from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import { formatPercent, formatRate, parseTrafficRatio } from '@/lib/admin/score-validation'
import { ErrorState } from '@/components/common/ErrorState'
import type { Variant, VariantResult } from '../types'

export function ABTestTab({ headers }: { headers: Record<string, string> }) {
  const [variants, setVariants] = useState<Variant[]>([])
  const [results, setResults] = useState<VariantResult[]>([])
  const [selectedExp, setSelectedExp] = useState('')
  const [resultsStatus, setResultsStatus] = useState<'loading' | 'ok' | 'error'>('loading')
  const [resultsAttempt, setResultsAttempt] = useState(0)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [form, setForm] = useState({ experiment_name: '', variant_name: '', description: '', traffic_ratio: '0.5' })
  const [submitting, setSubmitting] = useState(false)
  const [dialogError, setDialogError] = useState('')
  const [ratioError, setRatioError] = useState('')

  const fetchVariants = useCallback(() => {
    setLoading(true)
    fetch('/api/admin/score-validation/variants', { headers })
      .then(r => { if (!r.ok) throw new Error(`HTTP ${r.status}`); return r.json() })
      .then(d => setVariants(d.experiments ?? []))
      .catch(() => setError('バリアント一覧の取得に失敗しました'))
      .finally(() => setLoading(false))
  }, [])

  useEffect(() => { fetchVariants() }, [fetchVariants])

  // 実験の結果。選び直したら、前の実験の結果は出さずに読み込み中にし、
  // 選び直す前に投げた取得の応答は捨てる（SOCAIAGENT-814）。
  // 失敗は「結果データがありません」と分け、エラーと再読み込みを出す（SOCAIAGENT-815）。
  // 「結果確認」を押すたびに attempt を進め、同じ実験でも取り直す
  const showResults = (exp: string) => {
    setSelectedExp(exp)
    setResultsAttempt(a => a + 1)
  }

  useEffect(() => {
    if (!selectedExp) return
    let stale = false
    setResults([])
    setResultsStatus('loading')
    fetch(`/api/admin/score-validation/variants/results?experiment=${encodeURIComponent(selectedExp)}`, { headers })
      .then(r => { if (!r.ok) throw new Error(`HTTP ${r.status}`); return r.json() })
      .then(d => {
        if (stale) return
        setResults(d.results ?? [])
        setResultsStatus('ok')
      })
      .catch(() => { if (!stale) setResultsStatus('error') })
    return () => { stale = true }
  }, [selectedExp, resultsAttempt, headers])

  const closeCreate = () => {
    setCreateOpen(false)
    setForm({ experiment_name: '', variant_name: '', description: '', traffic_ratio: '0.5' })
    setDialogError('')
    setRatioError('')
  }

  const openCreate = () => {
    setDialogError('')
    setRatioError('')
    setCreateOpen(true)
  }

  const handleCreate = async () => {
    const ratio = parseTrafficRatio(form.traffic_ratio)
    if (ratio === null) {
      setRatioError('0 より大きく 1 以下の数を入れてください')
      return
    }
    setRatioError('')
    setDialogError('')
    setSubmitting(true)
    try {
      const res = await fetch('/api/admin/score-validation/variants', {
        method: 'POST',
        headers: { ...headers, 'Content-Type': 'application/json' },
        body: JSON.stringify({ ...form, traffic_ratio: ratio }),
      })
      if (!res.ok) {
        const data: unknown = await res.json().catch(() => null)
        const message =
          typeof data === 'object' &&
          data !== null &&
          'error' in data &&
          typeof data.error === 'string' &&
          data.error !== ''
            ? data.error
            : '作成に失敗しました'
        setDialogError(message)
        return
      }
      closeCreate()
      fetchVariants()
    } catch {
      setDialogError('作成に失敗しました。通信状況を確認して、もう一度お試しください')
    } finally {
      setSubmitting(false)
    }
  }

  const experiments = [...new Set(variants.map(v => v.experiment_name))]

  return (
    <Box>
      {error && <Alert severity="error" onClose={() => setError('')} sx={{ mb: 2 }}>{error}</Alert>}
      <Stack direction="row" justifyContent="flex-end" mb={2}>
        <Button variant="contained" startIcon={<AddIcon />} onClick={openCreate}>
          バリアント作成
        </Button>
      </Stack>

      <TableContainer component={Paper} elevation={0} variant="outlined">
        <Table size="small">
          <TableHead>
            <TableRow sx={{ bgcolor: '#f5f5f5' }}>
              <TableCell>実験名</TableCell>
              <TableCell>バリアント名</TableCell>
              <TableCell>説明</TableCell>
              <TableCell align="right">トラフィック比率</TableCell>
              <TableCell>ステータス</TableCell>
              <TableCell>作成日</TableCell>
              <TableCell />
            </TableRow>
          </TableHead>
          <TableBody>
            {loading ? (
              <TableSkeletonRows rows={3} columns={7} rowHeight={44} label="A/Bテストの一覧を読み込み中" />
            ) : variants.length === 0 ? (
              <TableRow>
                <TableCell colSpan={7} align="center" sx={{ py: 4, color: 'text.secondary' }}>
                  バリアントがありません
                </TableCell>
              </TableRow>
            ) : variants.map(v => (
              <TableRow key={v.id} hover>
                <TableCell><Typography fontWeight={500}>{v.experiment_name}</Typography></TableCell>
                <TableCell>{v.variant_name}</TableCell>
                <TableCell><Typography variant="body2" color="text.secondary">{v.description || '—'}</Typography></TableCell>
                <TableCell align="right">{formatPercent(v.traffic_ratio)}</TableCell>
                <TableCell>
                  <Chip label={v.is_active ? '有効' : '無効'} size="small" color={v.is_active ? 'success' : 'default'} />
                </TableCell>
                <TableCell>
                  <Typography variant="body2">{formatDate(v.created_at)}</Typography>
                </TableCell>
                <TableCell>
                  <Button size="small" onClick={() => showResults(v.experiment_name)}>
                    結果確認
                  </Button>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </TableContainer>

      {selectedExp && (
        <Box mt={4}>
          <Typography variant="h6" gutterBottom>
            実験結果: {selectedExp}
          </Typography>
          {resultsStatus === 'error' ? (
            <ErrorState
              title="実験結果の取得に失敗しました"
              description="時間をおいて、再読み込みしてください。"
              onRetry={() => setResultsAttempt(a => a + 1)}
            />
          ) : (
            <TableContainer component={Paper} elevation={0} variant="outlined">
              <Table size="small">
                <TableHead>
                  <TableRow sx={{ bgcolor: '#f5f5f5' }}>
                    <TableCell>バリアント</TableCell>
                    <TableCell align="right">サンプル数</TableCell>
                    <TableCell align="right">平均スコア</TableCell>
                    <TableCell align="right">通過率</TableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {resultsStatus === 'loading' ? (
                    <TableSkeletonRows rows={2} columns={4} rowHeight={38} label="実験結果を読み込み中" />
                  ) : results.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={4} align="center" sx={{ py: 3, color: 'text.secondary' }}>
                        結果データがありません
                      </TableCell>
                    </TableRow>
                  ) : results.map(r => (
                    <TableRow key={r.variant_name} hover>
                      <TableCell><Typography fontWeight={500}>{r.variant_name}</Typography></TableCell>
                      <TableCell align="right">{r.sample_count}</TableCell>
                      <TableCell align="right">{r.avg_score.toFixed(2)}</TableCell>
                      <TableCell align="right">{formatRate(r.pass_rate)}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
          )}
        </Box>
      )}

      <Dialog open={createOpen} onClose={() => { if (!submitting) closeCreate() }} maxWidth="sm" fullWidth aria-labelledby="variant-create-title">
        <DialogTitle id="variant-create-title">バリアント作成</DialogTitle>
        <DialogContent>
          <Stack spacing={2} mt={1}>
            {dialogError && <Alert severity="error" role="alert">{dialogError}</Alert>}
            <TextField
              label="実験名"
              value={form.experiment_name}
              onChange={e => setForm(f => ({ ...f, experiment_name: e.target.value }))}
              fullWidth
              required
            />
            <TextField
              label="バリアント名"
              value={form.variant_name}
              onChange={e => setForm(f => ({ ...f, variant_name: e.target.value }))}
              fullWidth
              required
            />
            <TextField
              label="説明"
              value={form.description}
              onChange={e => setForm(f => ({ ...f, description: e.target.value }))}
              fullWidth
              multiline
              rows={2}
            />
            <TextField
              label="トラフィック比率 (0より大きく1以下)"
              type="number"
              value={form.traffic_ratio}
              onChange={e => {
                setForm(f => ({ ...f, traffic_ratio: e.target.value }))
                setRatioError('')
              }}
              inputProps={{ min: 0, max: 1, step: 0.05 }}
              error={!!ratioError}
              helperText={ratioError}
              fullWidth
            />
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button disabled={submitting} onClick={closeCreate}>キャンセル</Button>
          <Button
            variant="contained"
            onClick={handleCreate}
            disabled={submitting || !form.experiment_name || !form.variant_name}
          >
            {submitting ? <CircularProgress size={20} /> : '作成'}
          </Button>
        </DialogActions>
      </Dialog>
    </Box>
  )
}

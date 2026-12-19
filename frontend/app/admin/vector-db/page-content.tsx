'use client'

import { TableSkeletonRows } from '@/components/common/ListSkeleton'
import { PageLoading } from '@/components/common/PageLoading'
import { useCallback, useEffect, useState } from 'react'
import Link from 'next/link'
import {
  Alert,
  Box,
  Button,
  Chip,
  Divider,
  FormControlLabel,
  IconButton,
  MenuItem,
  Paper,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  Typography,
} from '@mui/material'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import RefreshIcon from '@mui/icons-material/Refresh'
import { authService } from '@/lib/auth'
import { useRequireAdminRole } from '@/app/admin/hooks/useRequireAdminRole'
import { useRequirePlatformAdmin } from '@/lib/admin/use-require-platform-admin'

type CollectionStatus = {
  name: string
  exists: boolean
  count: number
  company_count?: number | null
  sources?: string[]
  doc_types?: string[]
  latest_fetched_at?: string | null
  error?: string
}

type VectorStatus = {
  backend: string
  host?: string | null
  port?: number | null
  company?: string | null
  collections: CollectionStatus[]
  total_documents: number
  message?: string
  error?: string
}

const DOC_TYPES = [
  { value: '', label: 'すべて' },
  { value: 'company_research', label: 'company_research' },
  { value: 'resume_review', label: 'resume_review' },
  { value: 'interview_hints', label: 'interview_hints' },
  { value: 'es_review', label: 'es_review' },
]

export default function PageContent() {
  const user = useRequireAdminRole('admin')
  return user ? <AuthorizedPageContent /> : null
}

function AuthorizedPageContent() {
  const platformReady = useRequirePlatformAdmin()
  const [company, setCompany] = useState('')
  const [status, setStatus] = useState<VectorStatus | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [reembedCompany, setReembedCompany] = useState('')
  const [docType, setDocType] = useState('')
  const [refresh, setRefresh] = useState(true)
  const [reembedBusy, setReembedBusy] = useState(false)
  const [reembedResult, setReembedResult] = useState('')

  const loadStatus = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const headers = authService.getAdminFetchHeaders()
      const qs = company.trim() ? `?company=${encodeURIComponent(company.trim())}` : ''
      const res = await fetch(`/api/admin/vector/status${qs}`, { headers, cache: 'no-store' })
      const data = await res.json()
      if (!res.ok) {
        throw new Error(data?.message || data?.error || `status ${res.status}`)
      }
      setStatus(data as VectorStatus)
    } catch (err) {
      setStatus(null)
      setError(err instanceof Error ? err.message : '取得に失敗しました')
    } finally {
      setLoading(false)
    }
  }, [company])

  useEffect(() => {
    if (!platformReady) return
    void loadStatus()
  }, [platformReady, loadStatus])

  if (!platformReady) return null

  const handleReembed = async () => {
    const name = reembedCompany.trim()
    if (!name) {
      setReembedResult('企業名を入力してください')
      return
    }
    setReembedBusy(true)
    setReembedResult('')
    try {
      const headers = {
        ...authService.getAdminFetchHeaders(),
        'Content-Type': 'application/json',
      }
      const res = await fetch('/api/admin/vector/reembed', {
        method: 'POST',
        headers,
        body: JSON.stringify({
          company_name: name,
          doc_type: docType || null,
          refresh,
        }),
      })
      const data = await res.json()
      if (!res.ok) {
        throw new Error(data?.message || data?.error || `reembed ${res.status}`)
      }
      setReembedResult(
        `削除 ${data.deleted ?? 0} 件 / refreshed=${Boolean(data.refreshed)} / sources=${(data.sources || []).join(',') || '-'}`,
      )
      await loadStatus()
    } catch (err) {
      setReembedResult(err instanceof Error ? err.message : '再埋め込みに失敗しました')
    } finally {
      setReembedBusy(false)
    }
  }

  return (
    <Box sx={{ p: 4, maxWidth: 1200, mx: 'auto' }}>
      <Stack direction="row" alignItems="center" spacing={1} sx={{ mb: 1 }}>
        <IconButton component={Link} href="/admin" aria-label="管理トップへ戻る">
          <ArrowBackIcon />
        </IconButton>
        <Typography variant="h4" component="h1" fontWeight="bold">
          AI/RAG 運用管理
        </Typography>
        <Box sx={{ ml: 'auto' }}>
          <IconButton
            aria-label="ステータスを更新"
            onClick={() => { void loadStatus() }}
            disabled={loading}
          >
            <RefreshIcon />
          </IconButton>
        </Box>
      </Stack>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 3 }}>
        RAG ベクトルDBのインデックス状況の確認と、企業ごとの再埋め込みを行います。
      </Typography>

      <Paper sx={{ p: 3, mb: 3 }}>
        <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2} alignItems={{ sm: 'center' }}>
          <TextField
            label="企業名フィルタ（任意）"
            value={company}
            onChange={(e) => setCompany(e.target.value)}
            fullWidth
          />
          <Button variant="contained" onClick={() => void loadStatus()} disabled={loading} sx={{ minWidth: 120 }}>
            更新
          </Button>
        </Stack>
        {loading && status && (
          <PageLoading
            message="インデックスの状況を読み込み中"
            fullScreen={false}
            showBrand={false}
            spinnerSize={24}
            sx={{ minHeight: 0, mt: 2, flexDirection: 'row', gap: 1 }}
          />
        )}
        {error && (
          <Alert severity="error" sx={{ mt: 2 }}>
            {error}
          </Alert>
        )}
        {(status || loading) && (
          <Box sx={{ mt: 2 }}>
            {status && (
              <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap sx={{ mb: 1 }}>
                <Chip label={status.backend} size="small" />
                <Chip label={`総ドキュメント ${status.total_documents}`} size="small" color="primary" />
                {status.company ? <Chip label={`filter: ${status.company}`} size="small" variant="outlined" /> : null}
              </Stack>
            )}
            <TableContainer>
              <Table size="small">
                <TableHead>
                  <TableRow>
                    <TableCell>コレクション</TableCell>
                    <TableCell align="right">件数</TableCell>
                    <TableCell align="right">企業件数</TableCell>
                    <TableCell>sources</TableCell>
                    <TableCell>最新 fetched_at</TableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {!status ? (
                    <TableSkeletonRows rows={3} columns={5} rowHeight={34} label="インデックスの状況を読み込み中" />
                  ) : (status.collections || []).map((c) => (
                    <TableRow key={c.name}>
                      <TableCell>
                        {c.name}
                        {!c.exists ? '（未作成）' : ''}
                      </TableCell>
                      <TableCell align="right">{c.count}</TableCell>
                      <TableCell align="right">
                        {c.company_count === undefined || c.company_count === null ? '-' : c.company_count}
                      </TableCell>
                      <TableCell>{(c.sources || []).join(', ') || '-'}</TableCell>
                      <TableCell>{c.latest_fetched_at || '-'}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
          </Box>
        )}
      </Paper>

      <Paper sx={{ p: 3 }}>
        <Typography variant="h6" gutterBottom>
          再埋め込み
        </Typography>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
          指定企業のベクトルを削除し、任意で WebSearch により再取得・再埋め込みします。
        </Typography>
        <Divider sx={{ mb: 2 }} />
        <Stack spacing={2}>
          <TextField
            label="企業名"
            value={reembedCompany}
            onChange={(e) => setReembedCompany(e.target.value)}
            fullWidth
            required
          />
          <TextField
            select
            label="doc_type"
            value={docType}
            onChange={(e) => setDocType(e.target.value)}
            fullWidth
          >
            {DOC_TYPES.map((d) => (
              <MenuItem key={d.value || 'all'} value={d.value}>
                {d.label}
              </MenuItem>
            ))}
          </TextField>
          <FormControlLabel
            control={<Switch checked={refresh} onChange={(e) => setRefresh(e.target.checked)} />}
            label="削除後に WebSearch で再取得する"
          />
          <Button variant="contained" color="warning" onClick={() => void handleReembed()} disabled={reembedBusy}>
            {reembedBusy ? '実行中…' : '削除 / 再埋め込みを実行'}
          </Button>
          {reembedResult && <Alert severity="info">{reembedResult}</Alert>}
        </Stack>
      </Paper>
    </Box>
  )
}

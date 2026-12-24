'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { formatDate, formatDateTime } from '@/lib/i18n/format'
import { useRequireAdminRole } from '@/app/admin/hooks/useRequireAdminRole'
import {
  Alert,
  Box,
  Button,
  Chip,
  Dialog,
  DialogContent,
  DialogTitle,
  IconButton,
  InputAdornment,
  MenuItem,
  Paper,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TablePagination,
  TableRow,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material'
import FileDownloadIcon from '@mui/icons-material/FileDownload'
import SearchIcon from '@mui/icons-material/Search'
import ExpandMoreIcon from '@mui/icons-material/ExpandMore'
import { adminFetchJson, toAdminErrorMessage } from '@/lib/admin/fetch'
import { AdminPageHeader } from '@/components/admin/AdminPageHeader'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'
import { SchoolFilterSelect } from '@/components/admin/SchoolFilterSelect'
import { ConversionFunnelCard } from '@/components/admin/ConversionFunnelCard'
import { InterviewHintGapsCard } from '@/components/admin/InterviewHintGapsCard'
import { canUseFeature, fetchEntitlements, type Entitlements } from '@/lib/entitlements'
import dynamic from 'next/dynamic'
import type { InterviewTrendPoint } from '@/lib/interview'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { TableSkeletonRows } from '@/components/common/ListSkeleton'
import { PageLoading } from '@/components/common/PageLoading'

// 学生の履歴ページと同じ推移グラフ。教員が数値表だけを見て
// 「伸びているのか停滞しているのか」を読み取れない状態を解消する(#1225)。
// recharts をダッシュボード本体のバンドルへ入れないため dynamic import する。
const InterviewTrendChart = dynamic(() => import('@/components/interview/InterviewTrendChart'), {
  ssr: false,
  loading: () => <PageLoading message="ダッシュボードのグラフを読み込み中" fullScreen={false} sx={{ minHeight: 260 }} />,
})

type UserSummary = {
  user_id: number
  name: string
  email: string
  role: string
  registered_at: string
  session_count: number
  last_session_at: string | null
  avg_score: number | null | undefined
}

type SessionEntry = {
  session_id: number
  ended_at: string | null
  avg_score: number | null | undefined
  scores: Record<string, number> | null
}

// セッション履歴を推移グラフの入力へ変換する。
// detailSessions は新しい順で来るので、グラフ用に古い順へ直す。
function toTrendPoints(sessions: SessionEntry[]): InterviewTrendPoint[] {
  return [...sessions]
    .reverse()
    .map(s => ({
      session_id: s.session_id,
      created_at: s.ended_at ?? '',
      logic: s.scores?.logic ?? null,
      specificity: s.scores?.specificity ?? null,
      ownership: s.scores?.ownership ?? null,
      communication: s.scores?.communication ?? null,
      enthusiasm: s.scores?.enthusiasm ?? null,
    }))
}

const SCORE_LABELS: Record<string, string> = {
  logic: '論理性',
  specificity: '具体性',
  ownership: '当事者意識',
  communication: '伝達力',
  enthusiasm: '熱意',
}

const SORT_OPTIONS = [
  { value: 'registered_desc', label: '登録日（新しい順）' },
  { value: 'avg_score_desc', label: '平均スコア（高い順）' },
  { value: 'avg_score_asc', label: '平均スコア（低い順）' },
  { value: 'session_count_desc', label: '練習回数（多い順）' },
]

function ScoreBadge({ score }: { score: number | null | undefined }) {
  if (score == null) return <Typography color="text.disabled" fontSize="0.85rem">—</Typography>
  const color = score >= 4 ? '#388e3c' : score >= 3 ? '#f57c00' : '#d32f2f'
  return (
    <Box sx={{
      display: 'inline-block', px: 1, py: 0.3, borderRadius: 1,
      bgcolor: color + '18', color, fontWeight: 700, fontSize: '0.85rem',
    }}>
      {score.toFixed(1)}
    </Box>
  )
}

export default function PageContent() {
  const user = useRequireAdminRole('adminOrStaff')
  return user ? <AuthorizedPageContent adminEmail={user.email} /> : null
}

function AuthorizedPageContent({ adminEmail }: { adminEmail: string }) {
  const [users, setUsers] = useState<UserSummary[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(0)
  const [rowsPerPage, setRowsPerPage] = useState(25)
  const [query, setQuery] = useState('')
  const [sort, setSort] = useState('registered_desc')
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [schoolId, setSchoolId] = useState<number | undefined>(undefined)
  const [entitlements, setEntitlements] = useState<Entitlements | null>(null)

  const [detailUser, setDetailUser] = useState<UserSummary | null>(null)
  const [detailSessions, setDetailSessions] = useState<SessionEntry[]>([])
  const [detailLoading, setDetailLoading] = useState(false)
  const [detailError, setDetailError] = useState('')
  // 面接詳細の応答の順序を管理する連番。別の学生を開く・再試行・閉じるたびに +1 し、古い応答は捨てる
  const detailSeq = useRef(0)

  useEffect(() => {
    void fetchEntitlements().then(setEntitlements).catch(() => setEntitlements(null))
  }, [])

  const fetchUsers = useCallback(async (isCancelled?: () => boolean) => {
    if (!adminEmail) return
    setLoading(true)
    setError('')
    try {
      const params = new URLSearchParams({
        page: String(page + 1),
        limit: String(rowsPerPage),
        sort,
        ...(query ? { query } : {}),
        ...(schoolId !== undefined ? { school_id: String(schoolId) } : {}),
      })
      const res = await fetch(`/api/admin/dashboard/users?${params}`, {
        headers: { 'X-Admin-Email': adminEmail },
      })
      if (!res.ok) throw new Error('データの取得に失敗しました')
      const data = await res.json()
      if (isCancelled?.()) return
      setUsers(data.users ?? [])
      setTotal(data.total ?? 0)
    } catch (e: unknown) {
      if (!isCancelled?.()) setError(e instanceof Error ? e.message : 'データの取得に失敗しました')
    } finally {
      if (!isCancelled?.()) setLoading(false)
    }
  }, [adminEmail, page, rowsPerPage, sort, query, schoolId])

  // 検索クエリ入力のたびに即座にリクエストすると、ネットワークの揺らぎで古い
  // レスポンスが新しい検索結果を上書きすることがあるため、デバウンス+キャンセルする
  useEffect(() => {
    let cancelled = false
    const timer = setTimeout(() => {
      fetchUsers(() => cancelled)
    }, query ? 400 : 0)
    return () => { cancelled = true; clearTimeout(timer) }
  }, [fetchUsers, query])

  const handleExport = async () => {
    const exportUrl = schoolId !== undefined
      ? `/api/admin/dashboard/export?school_id=${schoolId}`
      : '/api/admin/dashboard/export'
    setError('')
    try {
      const res = await fetch(exportUrl, { headers: { 'X-Admin-Email': adminEmail } })
      // 失敗時のエラーJSONを user_scores.csv として保存させない
      if (!res.ok) {
        setError(res.status === 413
          ? '出力対象が多すぎます。学校で絞り込んで出力してください。'
          : 'CSV の出力に失敗しました。しばらくしてから再試行してください。')
        return
      }
      const url = URL.createObjectURL(await res.blob())
      const link = document.createElement('a')
      link.href = url
      link.download = 'user_scores.csv'
      link.click()
      URL.revokeObjectURL(url)
    } catch {
      setError('通信エラーが発生しました。しばらくしてから再試行してください。')
    }
  }

  /** 面接履歴を取得して表示を更新する。応答が古くなっていれば何もしない。 */
  const loadDetail = async (user: UserSummary) => {
    const seq = ++detailSeq.current
    setDetailSessions([])
    setDetailError('')
    setDetailLoading(true)
    try {
      const data = await adminFetchJson<{ sessions?: SessionEntry[] }>(
        `/api/admin/dashboard/users/${user.user_id}/sessions`,
        { headers: { 'X-Admin-Email': adminEmail } },
        '面接履歴の取得に失敗しました',
      )
      if (seq !== detailSeq.current) return
      const sessions = data?.sessions
      if (sessions != null && !Array.isArray(sessions)) {
        setDetailError('面接履歴の取得に失敗しました')
        return
      }
      setDetailSessions(sessions ?? [])
    } catch (e) {
      if (seq !== detailSeq.current) return
      setDetailError(toAdminErrorMessage(e))
    } finally {
      if (seq === detailSeq.current) setDetailLoading(false)
    }
  }

  const handleOpenDetail = (user: UserSummary) => {
    setDetailUser(user)
    void loadDetail(user)
  }

  const handleCloseDetail = () => {
    detailSeq.current += 1
    setDetailLoading(false)
    setDetailUser(null)
  }

  return (
    <PageContainer maxWidth={ADMIN_PAGE_WIDTH.wide}>
      <AdminPageHeader
        title="ユーザー別スコアダッシュボード"
        backHref="/admin"
        actions={
          <Tooltip title={canUseFeature(entitlements, 'export') ? '' : 'Pro プランで利用できます'}>
            <span>
              <Button
                variant="outlined"
                startIcon={<FileDownloadIcon />}
                onClick={handleExport}
                disabled={!canUseFeature(entitlements, 'export')}
              >
                CSV エクスポート
              </Button>
            </span>
          </Tooltip>
        }
      />

      {error && (
        <Alert severity="error" onClose={() => setError('')} sx={{ mb: 2 }}>
          {error}
        </Alert>
      )}

      {/* Filters */}
      {/* 狭幅では縦積みにする。
          横並びのまま minWidth:220 の並び替えと学校フィルターを置くと、
          390px で document.scrollWidth が 468px になり画面全体が横スクロールした。
          検索欄も極端に縮んで入力内容が読めなくなる。 */}
      <Stack
        direction={{ xs: 'column', md: 'row' }}
        spacing={2}
        mb={2}
        sx={{ alignItems: { xs: 'stretch', md: 'center' } }}
      >
        <TextField
          placeholder="名前・メール・学校名で検索"
          inputProps={{ 'aria-label': '名前・メール・学校名で検索' }}
          value={query}
          onChange={e => { setQuery(e.target.value); setPage(0) }}
          size="small"
          sx={{ flex: { md: 1 }, minWidth: 0 }}
          InputProps={{
            startAdornment: <InputAdornment position="start"><SearchIcon fontSize="small" /></InputAdornment>
          }}
        />
        <TextField
          select
          label="並び替え"
          value={sort}
          onChange={e => { setSort(e.target.value); setPage(0) }}
          size="small"
          // 狭幅では幅いっぱい。md以上だけ固定幅にする。
          sx={{ minWidth: { xs: 0, md: 220 }, width: { xs: '100%', md: 'auto' } }}
        >
          {SORT_OPTIONS.map(opt => (
            <MenuItem key={opt.value} value={opt.value}>{opt.label}</MenuItem>
          ))}
        </TextField>
        <SchoolFilterSelect value={schoolId} onChange={(id) => { setSchoolId(id); setPage(0) }} />
      </Stack>

      {/* 診断→面接→ES→応募→内定のファネル（#2039）。学校の選択は一覧と共通 */}
      <ConversionFunnelCard adminEmail={adminEmail} schoolId={schoolId} />

      {/* 面接練習で面接傾向を出せなかった企業（管理者が企業情報を取りに行く） */}
      <InterviewHintGapsCard adminEmail={adminEmail} />

      {/* Table */}
      <Paper elevation={0} sx={{ border: '1px solid', borderColor: 'divider', borderRadius: 1 }}>
        <TableContainer>
          <Table size="small">
            <TableHead>
              <TableRow sx={{ bgcolor: '#f5f5f5' }}>
                <TableCell>名前</TableCell>
                <TableCell>メール</TableCell>
                <TableCell>区分</TableCell>
                <TableCell>登録日</TableCell>
                <TableCell align="right">練習回数</TableCell>
                <TableCell>最終練習日</TableCell>
                <TableCell align="center">平均スコア</TableCell>
                <TableCell />
              </TableRow>
            </TableHead>
            <TableBody>
              {loading ? (
                <TableSkeletonRows columns={8} label="ユーザーを読み込み中" />
              ) : users.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={8}>
                    {query ? (
                      <EmptyState title="検索に一致するユーザーはいません" description="名前やメールアドレスの一部で検索し直すか、検索語を消して全員を表示してください。" />
                    ) : (
                      <EmptyState title="まだユーザーがいません" description="学生がアカウントを作ると、ここに表示されます。学校を絞り込んでいる場合は、ほかの学校も確認してください。" />
                    )}
                  </TableCell>
                </TableRow>
              ) : users.map(u => (
                <TableRow key={u.user_id} hover>
                  <TableCell>
                    <Typography fontWeight={500}>{u.name || '—'}</Typography>
                  </TableCell>
                  <TableCell>
                    <Typography variant="body2" color="text.secondary">{u.email}</Typography>
                  </TableCell>
                  <TableCell>
                    <Chip label={u.role || '新卒'} size="small" variant="outlined" />
                  </TableCell>
                  <TableCell>
                    <Typography variant="body2">
                      {formatDate(u.registered_at)}
                    </Typography>
                  </TableCell>
                  <TableCell align="right">
                    <Typography fontWeight={u.session_count > 0 ? 600 : 400} color={u.session_count > 0 ? 'primary' : 'text.secondary'}>
                      {u.session_count}
                    </Typography>
                  </TableCell>
                  <TableCell>
                    <Typography variant="body2" color="text.secondary">
                      {u.last_session_at
                        ? formatDate(u.last_session_at)
                        : '—'}
                    </Typography>
                  </TableCell>
                  <TableCell align="center">
                    <ScoreBadge score={u.avg_score} />
                  </TableCell>
                  <TableCell>
                    <Tooltip title="セッション詳細">
                      <IconButton size="small" onClick={() => handleOpenDetail(u)} disabled={u.session_count === 0} aria-label="利用者の詳細を開く">
                        <ExpandMoreIcon fontSize="small" />
                      </IconButton>
                    </Tooltip>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </TableContainer>
        <TablePagination
          component="div"
          count={total}
          page={page}
          onPageChange={(_, p) => setPage(p)}
          rowsPerPage={rowsPerPage}
          onRowsPerPageChange={e => { setRowsPerPage(Number(e.target.value)); setPage(0) }}
          rowsPerPageOptions={[10, 25, 50]}
          labelRowsPerPage="表示件数:"
          labelDisplayedRows={({ from, to, count }) => `${from}–${to} / ${count}`}
        />
      </Paper>

      {/* Session detail dialog */}
      <Dialog open={!!detailUser} onClose={handleCloseDetail} maxWidth="md" fullWidth aria-labelledby="admin-session-history-title">
        <DialogTitle id="admin-session-history-title">
          {detailUser?.name || detailUser?.email} — セッション履歴
        </DialogTitle>
        <DialogContent>
          {detailLoading ? (
            <ListSkeleton rows={2} label="セッション履歴を読み込み中" />
          ) : detailError ? (
            <Alert
              severity="error"
              action={
                <Button color="inherit" size="small" onClick={() => detailUser && void loadDetail(detailUser)}>
                  再試行
                </Button>
              }
            >
              {detailError}
            </Alert>
          ) : detailSessions.length === 0 ? (
            <EmptyState title="この学生はまだAI面接を受けていません" description="面接を受けると、スコアの推移と各回の記録がここに表示されます。" />
          ) : (
            <>
              {detailSessions.length >= 2 && (
                <Box sx={{ height: 260, mb: 2 }}>
                  <InterviewTrendChart points={toTrendPoints(detailSessions)} />
                </Box>
              )}
            <TableContainer>
              <Table size="small">
                <TableHead>
                  <TableRow sx={{ bgcolor: '#f5f5f5' }}>
                    <TableCell>終了日時</TableCell>
                    <TableCell align="center">平均スコア</TableCell>
                    {Object.keys(SCORE_LABELS).map(k => (
                      <TableCell key={k} align="center">{SCORE_LABELS[k]}</TableCell>
                    ))}
                  </TableRow>
                </TableHead>
                <TableBody>
                  {detailSessions.map(s => (
                    <TableRow key={s.session_id} hover>
                      <TableCell>
                        {s.ended_at
                          ? formatDateTime(s.ended_at, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
                          : '—'}
                      </TableCell>
                      <TableCell align="center"><ScoreBadge score={s.avg_score} /></TableCell>
                      {Object.keys(SCORE_LABELS).map(k => (
                        <TableCell key={k} align="center">
                          <ScoreBadge score={s.scores?.[k] ?? null} />
                        </TableCell>
                      ))}
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
            </>
          )}
        </DialogContent>
      </Dialog>
    </PageContainer>
  )
}

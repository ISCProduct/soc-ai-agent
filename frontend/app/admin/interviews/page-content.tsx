'use client'

import { useEffect, useState } from 'react'
import { formatDateTime } from '@/lib/i18n/format'
import { useRequireAdminRole } from '@/app/admin/hooks/useRequireAdminRole'
import Link from 'next/link'
import {
  Button,
  Stack,
  TableBody,
  TableCell,
  TableHead,
  TablePagination,
  TableRow,
  TextField,
} from '@mui/material'
import { authService } from '@/lib/auth'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'
import { AdminPageHeader } from '@/components/admin/AdminPageHeader'
import { AdminPanel, AdminPanelBody } from '@/components/admin/AdminPanel'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { AdminTableWrapper } from '@/components/admin/AdminTableWrapper'
import { StatusBadge } from '@/components/admin/StatusBadge'
import { SchoolFilterSelect } from '@/components/admin/SchoolFilterSelect'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'

type InterviewSession = {
  id: number
  user_id: number
  /** 学生の氏名。権限のある管理者にだけ返る。未登録は空 */
  student_name?: string
  status: string
  company_name?: string
  position?: string
  language?: string
  started_at?: string
  finished_at?: string
  created_at?: string
}

const STATUS_LABEL: Record<string, { label: string; color: 'default' | 'primary' | 'success' | 'error' }> = {
  created: { label: '作成済み', color: 'default' },
  started: { label: '進行中', color: 'primary' },
  finished: { label: '完了', color: 'success' },
  error: { label: 'エラー', color: 'error' },
}

const PAGE_SIZE_OPTIONS = [10, 25, 50]

export default function PageContent() {
  const user = useRequireAdminRole('adminOrStaff')
  return user ? <AuthorizedPageContent /> : null
}

function AuthorizedPageContent() {
  const [sessions, setSessions] = useState<InterviewSession[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(0)
  const [rowsPerPage, setRowsPerPage] = useState(25)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [schoolId, setSchoolId] = useState<number | undefined>(undefined)
  /** 入力中の氏名。入力が止まってから appliedQuery に反映して取り直す */
  const [query, setQuery] = useState('')
  const [appliedQuery, setAppliedQuery] = useState('')

  // 入力が止まってから検索する。検索語が変わったらページを先頭に戻す
  useEffect(() => {
    const next = query.trim()
    if (next === appliedQuery) return
    const timer = setTimeout(() => {
      setAppliedQuery(next)
      setPage(0)
    }, 400)
    return () => clearTimeout(timer)
  }, [query, appliedQuery])

  useEffect(() => {
    // ページ・学校を素早く切り替えたとき、後着の古い応答で一覧を上書きしない
    let stale = false
    const fetchSessions = async () => {
      setError('')
      setLoading(true)
      const params = new URLSearchParams({
        page: String(page + 1),
        limit: String(rowsPerPage),
      })
      if (schoolId !== undefined) params.set('school_id', String(schoolId))
      if (appliedQuery) params.set('q', appliedQuery)
      try {
        const response = await fetch(`/api/admin/interviews?${params}`, {
          headers: authService.getAdminFetchHeaders(),
        })
        const data = await response.json()
        if (stale) return
        if (!response.ok) {
          setError(data?.error || '面接セッション一覧の取得に失敗しました')
          return
        }
        setSessions(data?.sessions || [])
        setTotal(data?.total ?? 0)
      } catch {
        if (!stale) setError('面接セッション一覧の取得に失敗しました。通信状況を確認して再読み込みしてください')
      } finally {
        if (!stale) setLoading(false)
      }
    }
    fetchSessions()
    return () => { stale = true }
  }, [page, rowsPerPage, schoolId, appliedQuery])

  const handleChangePage = (_: unknown, newPage: number) => setPage(newPage)
  const handleChangeRowsPerPage = (e: React.ChangeEvent<HTMLInputElement>) => {
    setRowsPerPage(parseInt(e.target.value, 10))
    setPage(0)
  }

  return (
    <PageContainer maxWidth={ADMIN_PAGE_WIDTH.wide}>
      <AdminPageHeader
        title="面接管理"
        description="全ユーザーの面接セッション一覧です。動画を確認するには詳細ページを開いてください。"
        backHref="/admin"
      />

      <ErrorAlert error={error} />

      <AdminPanel title="セッション一覧">
        <AdminPanelBody>
          <Stack direction="row" spacing={2} alignItems="center" sx={{ mb: 2, flexWrap: 'wrap' }}>
            <TextField
              size="small"
              type="search"
              label="学生の氏名で検索"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              sx={{ minWidth: 240 }}
            />
            <SchoolFilterSelect value={schoolId} onChange={(id) => { setSchoolId(id); setPage(0) }} />
          </Stack>
          {loading ? (
            <ListSkeleton rows={3} label="面接セッションを読み込み中" />
          ) : sessions.length === 0 ? (
            error ? null : appliedQuery ? (
              <EmptyState
                title="この条件に当てはまる面接セッションはありません"
                description="氏名の検索語を変えるか、学校の絞り込みを見直してください。"
              />
            ) : (
              <EmptyState
                title="まだ面接セッションはありません"
                description="学生がAI面接を受けると、ここに一覧で表示されます。学校を絞り込んでいる場合は、ほかの学校も確認してください。"
              />
            )
          ) : (
            <>
              <AdminTableWrapper>
                  <TableHead>
                    <TableRow>
                      <TableCell>学生</TableCell>
                      <TableCell>志望企業</TableCell>
                      <TableCell>ポジション</TableCell>
                      <TableCell>ステータス</TableCell>
                      <TableCell>開始日時</TableCell>
                      <TableCell align="right">操作</TableCell>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {sessions.map((session) => {
                      const st = STATUS_LABEL[session.status] ?? { label: session.status, color: 'default' as const }
                      return (
                        <TableRow key={session.id}>
                          <TableCell>{session.student_name || '氏名未登録'}</TableCell>
                          <TableCell>{session.company_name || '—'}</TableCell>
                          <TableCell>{session.position || '—'}</TableCell>
                          <TableCell>
                            <StatusBadge status={session.status} fallbackLabel={st.label} />
                          </TableCell>
                          <TableCell>
                            {session.started_at
                              ? formatDateTime(session.started_at)
                              : '—'}
                          </TableCell>
                          <TableCell align="right">
                            <Button
                              size="small"
                              variant="outlined"
                              component={Link}
                              href={`/admin/interviews/${session.id}`}
                            >
                              詳細・動画
                            </Button>
                          </TableCell>
                        </TableRow>
                      )
                    })}
                  </TableBody>
              </AdminTableWrapper>
              <TablePagination
                component="div"
                count={total}
                page={page}
                onPageChange={handleChangePage}
                rowsPerPage={rowsPerPage}
                onRowsPerPageChange={handleChangeRowsPerPage}
                rowsPerPageOptions={PAGE_SIZE_OPTIONS}
                labelRowsPerPage="表示件数:"
                labelDisplayedRows={({ from, to, count }) => `${from}–${to} / ${count}件`}
              />
            </>
          )}
        </AdminPanelBody>
      </AdminPanel>
    </PageContainer>
  )
}

'use client'

import { useEffect, useRef, useState } from 'react'
import {
  Button,
  FormControl,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  TableBody,
  TableCell,
  TableHead,
  TablePagination,
  TableRow,
  TextField,
  Typography,
} from '@mui/material'
import { authService } from '@/lib/auth'
import { useRequireAdminRole } from '@/app/admin/hooks/useRequireAdminRole'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'
import { AdminPageHeader } from '@/components/admin/AdminPageHeader'
import { AdminPanel, AdminPanelBody } from '@/components/admin/AdminPanel'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { AdminTableWrapper } from '@/components/admin/AdminTableWrapper'
import { StatusBadge } from '@/components/admin/StatusBadge'
import { APPLICATION_STATUSES, STATUS_LABELS, adminNextStatuses } from '@/lib/application-status'
import { SchoolFilterSelect } from '@/components/admin/SchoolFilterSelect'
import type { SchoolAccessResolution } from '@/lib/admin/school-access'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'

type AdminApplication = {
  id: number
  user_id: number
  company_id: number
  company_name: string
  /** 学生の氏名。権限のある管理者にだけ返る。未登録は空 */
  user_name?: string
  user_email?: string
  status: string
  notes: string
}

/** 1ページの件数。API の上限（100件）以内で、既定値と揃える（SOCAIAGENT-739） */
const PAGE_SIZE = 50

export default function PageContent() {
  const user = useRequireAdminRole('adminOrStaff')
  return user ? <AuthorizedPageContent /> : null
}

function AuthorizedPageContent() {
  const [applications, setApplications] = useState<AdminApplication[]>([])
  /** 条件に合う総件数。API は新しい順に PAGE_SIZE 件ずつ返す（SOCAIAGENT-739） */
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(0)
  const [statusFilter, setStatusFilter] = useState('')
  /** 入力中の氏名。入力が止まってから appliedQuery に反映して取り直す */
  const [query, setQuery] = useState('')
  const [appliedQuery, setAppliedQuery] = useState('')
  const [error, setError] = useState('')
  /** 行の保存失敗。別の行を保存しても、ほかの行の失敗は残す */
  const [rowErrors, setRowErrors] = useState<Record<number, string>>({})
  const [loading, setLoading] = useState(true)
  /** 絞り込みを素早く切り替えたとき、後着の古い応答で一覧を上書きしないための番号 */
  const loadSeq = useRef(0)
  /**
   * 保存成功時点の loadSeq。それ以前に始まった一覧応答は、保存した行だけ上書きしない。
   * 保存時に loadSeq は進めない。進めると、先行取得の finally が loading を戻せなくなる。
   */
  const savedRows = useRef<Map<number, { status: string; notes: string; loadSeqAtSave: number }>>(new Map())
  const [pending, setPending] = useState<Record<number, { status: string; notes: string }>>({})
  /** 保存中の応募ID。同じ行の「更新」の連打を防ぐ（行ごと。ほかの行は押せる） */
  const [savingIds, setSavingIds] = useState<Set<number>>(new Set())
  // 担当校を持つ管理者(先生)は school_id が必須（未指定は 400）。
  // 解決前に一覧を取ると必ず失敗するため、scopeReady で初回ロードを待たせる(#1157)
  const [schoolId, setSchoolId] = useState<number | undefined>(undefined)
  const [scopeReady, setScopeReady] = useState(false)

  // 学校アクセスの解決は SchoolFilterSelect に任せ、完了通知を受けて初回ロードする。
  // ページ側でも fetch すると /api/admin/me/school-access を二重に叩くことになる。
  const handleScopeResolved = (result: SchoolAccessResolution) => {
    if (!result.ok) setError(result.error)
    setScopeReady(true)
  }

  const load = async (status = statusFilter, school = schoolId, p = page, q = appliedQuery) => {
    const seq = ++loadSeq.current
    setError('')
    setLoading(true)
    const params = new URLSearchParams()
    if (status) params.set('status', status)
    if (school !== undefined) params.set('school_id', String(school))
    if (q) params.set('q', q)
    params.set('limit', String(PAGE_SIZE))
    if (p > 0) params.set('offset', String(p * PAGE_SIZE))
    const qs = params.toString()
    try {
      const res = await fetch(`/api/admin/applications${qs ? `?${qs}` : ''}`, {
        headers: authService.getAdminFetchHeaders(),
      })
      const data = await res.json()
      if (seq !== loadSeq.current) return
      if (!res.ok) {
        setError(data?.error || '応募一覧の取得に失敗しました')
        return
      }
      const list: AdminApplication[] = (data?.applications || []).map((row: AdminApplication) => {
        const saved = savedRows.current.get(row.id)
        if (!saved) return row
        // この取得は保存より後に始まっている。サーバの値を使い、保護は捨てる
        if (seq > saved.loadSeqAtSave) {
          savedRows.current.delete(row.id)
          return row
        }
        return { ...row, status: saved.status, notes: saved.notes }
      })
      const nextTotal = typeof data?.total === 'number' ? data.total : list.length
      // 更新で総件数が減り、今のページが最終ページを超えたら有効な最終ページで取り直す（page 変更で effect が再取得する）
      const lastPage = Math.max(0, Math.ceil(nextTotal / PAGE_SIZE) - 1)
      if (p > lastPage) {
        setPage(lastPage)
        return
      }
      setApplications(list)
      setTotal(nextTotal)
    } catch {
      if (seq === loadSeq.current) setError('応募一覧の取得に失敗しました。通信状況を確認して再読み込みしてください')
    } finally {
      if (seq === loadSeq.current) setLoading(false)
    }
  }

  useEffect(() => {
    if (!scopeReady) return
    void load()
  }, [statusFilter, schoolId, scopeReady, page, appliedQuery])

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

  const clearRowError = (id: number) => {
    setRowErrors((prev) => {
      if (!prev[id]) return prev
      const copy = { ...prev }
      delete copy[id]
      return copy
    })
  }

  const save = async (app: AdminApplication) => {
    if (savingIds.has(app.id)) return
    const next = pending[app.id] ?? { status: app.status, notes: app.notes || '' }
    const body: { status: string; notes?: string } = { status: next.status }
    if (next.notes !== (app.notes || '')) {
      body.notes = next.notes
    }
    const who = app.company_name || `応募ID ${app.id}`
    clearRowError(app.id)
    setSavingIds((prev) => new Set(prev).add(app.id))
    try {
      const res = await fetch(`/api/admin/applications/${app.id}/status`, {
        method: 'PATCH',
        headers: {
          'Content-Type': 'application/json',
          ...authService.getAdminFetchHeaders(),
        },
        body: JSON.stringify(body),
      })
      const data: { status?: string; notes?: string; error?: string; message?: string } | null =
        await res.json().catch(() => null)
      if (!res.ok) {
        const detail = data?.error || data?.message || 'もう一度お試しください'
        setRowErrors((prev) => ({
          ...prev,
          [app.id]: `${who}のステータスを更新できませんでした。${detail}`,
        }))
        return
      }
      clearRowError(app.id)
      setPending((prev) => {
        const copy = { ...prev }
        delete copy[app.id]
        return copy
      })
      const savedStatus = data?.status ?? next.status
      const savedNotes = data?.notes ?? next.notes
      savedRows.current.set(app.id, {
        status: savedStatus,
        notes: savedNotes,
        loadSeqAtSave: loadSeq.current,
      })
      // 一覧を取り直さず、保存した行だけ差し替える（全体のスケルトンに戻さない）。
      // 絞り込みに合わなくなった行はその場に残り、次の読み込みで消える。
      setApplications((prev) =>
        prev.map((a) =>
          a.id === app.id
            ? { ...a, status: savedStatus, notes: savedNotes }
            : a,
        ),
      )
    } catch {
      setRowErrors((prev) => ({
        ...prev,
        [app.id]: `${who}のステータスを更新できませんでした。通信状況を確認して、もう一度お試しください`,
      }))
    } finally {
      setSavingIds((prev) => {
        const copy = new Set(prev)
        copy.delete(app.id)
        return copy
      })
    }
  }

  return (
    <PageContainer maxWidth={ADMIN_PAGE_WIDTH.wide}>
      <AdminPageHeader
        title="応募・選考管理"
        description="学生の応募一覧を確認し、許可された遷移でステータスを更新します。"
        backHref="/admin"
      />
      <ErrorAlert error={error} />
      <AdminPanel title="応募一覧">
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
            <FormControl size="small" sx={{ minWidth: 200 }}>
              <InputLabel id="admin-application-status-filter-label">ステータス</InputLabel>
              <Select
                labelId="admin-application-status-filter-label"
                value={statusFilter}
                label="ステータス"
                onChange={(e) => {
                  setStatusFilter(e.target.value)
                  setPage(0)
                }}
              >
                <MenuItem value="">すべて</MenuItem>
                {APPLICATION_STATUSES.map((s) => (
                  <MenuItem key={s} value={s}>
                    {STATUS_LABELS[s] || s}
                  </MenuItem>
                ))}
              </Select>
            </FormControl>
            {/* 担当校が1校の管理者には表示されず自動適用される(#798 の既存コンポーネント) */}
            <SchoolFilterSelect
              value={schoolId}
              onChange={(id) => {
                setSchoolId(id)
                setPage(0)
              }}
              onResolved={handleScopeResolved}
            />
          </Stack>
          {loading ? (
            <ListSkeleton rows={3} label="応募を読み込み中" />
          ) : applications.length === 0 ? (
            error ? null : statusFilter || appliedQuery ? (
              <EmptyState
                title="この条件に当てはまる応募はありません"
                description="氏名の検索語を変えるか、ステータスを「すべて」に戻すと、ほかの応募も表示されます。"
              />
            ) : (
              <EmptyState
                title="まだ応募はありません"
                description="学生が企業へ応募すると、ここに一覧で表示されます。"
              />
            )
          ) : (
            <>
              <AdminTableWrapper>
                <TableHead>
                  <TableRow>
                    <TableCell>学生</TableCell>
                    <TableCell>企業</TableCell>
                    <TableCell>ステータス</TableCell>
                    <TableCell>メモ</TableCell>
                    <TableCell />
                  </TableRow>
                </TableHead>
                <TableBody>
                  {applications.map((app) => {
                    const edit = pending[app.id] ?? { status: app.status, notes: app.notes || '' }
                    const nexts = adminNextStatuses(app.status)
                    const saving = savingIds.has(app.id)
                    const rowError = rowErrors[app.id]
                    return (
                      <TableRow key={app.id}>
                        <TableCell>
                          {app.user_name || '氏名未登録'}
                          {app.user_email && (
                            <Typography variant="caption" color="text.secondary" display="block">
                              {app.user_email}
                            </Typography>
                          )}
                        </TableCell>
                        <TableCell>{app.company_name || app.company_id}</TableCell>
                        <TableCell>
                          {nexts.length === 0 ? (
                            <StatusBadge status={app.status} fallbackLabel={STATUS_LABELS[app.status] || app.status} />
                          ) : (
                            <Select
                              size="small"
                              disabled={saving}
                              inputProps={{ 'aria-label': `応募 ${app.id} のステータス` }}
                              value={edit.status}
                              onChange={(e) =>
                                setPending((prev) => ({
                                  ...prev,
                                  [app.id]: { ...edit, status: e.target.value },
                                }))
                              }
                            >
                              <MenuItem value={app.status}>{STATUS_LABELS[app.status] || app.status}</MenuItem>
                              {nexts.map((s) => (
                                <MenuItem key={s} value={s}>
                                  {STATUS_LABELS[s] || s}
                                </MenuItem>
                              ))}
                            </Select>
                          )}
                        </TableCell>
                        <TableCell>
                          <TextField
                            size="small"
                            disabled={saving}
                            slotProps={{ htmlInput: { 'aria-label': `応募 ${app.id} のメモ` } }}
                            value={edit.notes}
                            onChange={(e) =>
                              setPending((prev) => ({
                                ...prev,
                                [app.id]: { ...edit, notes: e.target.value },
                              }))
                            }
                          />
                        </TableCell>
                        <TableCell>
                          <Button
                            size="small"
                            variant="contained"
                            disabled={saving}
                            onClick={() => void save(app)}
                          >
                            更新
                          </Button>
                          {rowError ? (
                            <Typography role="alert" color="error" variant="body2" sx={{ mt: 1 }}>
                              {rowError}
                            </Typography>
                          ) : null}
                        </TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </AdminTableWrapper>
              {total > PAGE_SIZE && (
                <TablePagination
                  component="div"
                  count={total}
                  page={page}
                  onPageChange={(_, next) => setPage(next)}
                  rowsPerPage={PAGE_SIZE}
                  rowsPerPageOptions={[]}
                  labelDisplayedRows={({ from, to, count }) => `${from}–${to} / ${count}件`}
                  getItemAriaLabel={(type) => (type === 'next' ? '次のページ' : '前のページ')}
                  sx={{ '& .MuiTablePagination-actions button': { minWidth: 44, minHeight: 44 } }}
                />
              )}
            </>
          )}
        </AdminPanelBody>
      </AdminPanel>
    </PageContainer>
  )
}

'use client'

import { useEffect, useState } from 'react'
import {
  Alert,
  AlertTitle,
  Button,
  Chip,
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
import { adminFetchJson, toAdminErrorMessage } from '@/lib/admin/fetch'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'
import { AdminPageHeader } from '@/components/admin/AdminPageHeader'
import { AdminPanel, AdminPanelBody } from '@/components/admin/AdminPanel'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { AdminTableWrapper } from '@/components/admin/AdminTableWrapper'
import { SchoolFilterSelect } from '@/components/admin/SchoolFilterSelect'
import { getAdminSchoolAccess } from '@/lib/admin/school-access'
import { formatAdminTimestamp } from '@/lib/admin/format-timestamp'

type AdminUser = {
  id: number
  email: string
  name: string
  is_guest: boolean
  is_admin: boolean
  is_staff?: boolean
  target_level?: string
  school_name?: string
  created_at: string
  updated_at: string
}

const PAGE_SIZE_OPTIONS = [10, 25, 50]

export default function PageContent() {
  const user = useRequireAdminRole('adminOrStaff')
  return user ? <AuthorizedPageContent /> : null
}

function AuthorizedPageContent() {
  const [users, setUsers] = useState<AdminUser[]>([])
  const [total, setTotal] = useState(0)
  // 操作（権限の変更・削除）の失敗。一覧は消さない
  const [error, setError] = useState('')
  // 一覧の取得の失敗と、一度でも取得できたか（SOCAIAGENT-1015）。
  // 取得前・取得失敗のときに「該当するユーザーがいません」を出さない（0 件と誤解させない）
  const [loadError, setLoadError] = useState('')
  const [loaded, setLoaded] = useState(false)
  const [query, setQuery] = useState('')
  const [page, setPage] = useState(0)
  const [rowsPerPage, setRowsPerPage] = useState(25)
  // 削除のあとなど、同じ条件で一覧を取得し直したいときに進める
  const [reloadKey, setReloadKey] = useState(0)
  const [loading, setLoading] = useState(false)
  // 削除のあと一覧を取り直している間。古い行を残さず、空表示も挟まない
  const [reloading, setReloading] = useState(false)
  // 完全削除の確認ダイアログで確認中のユーザー。null なら閉じている
  const [deleteTarget, setDeleteTarget] = useState<AdminUser | null>(null)
  // 権限の付与・剥奪の確認ダイアログで確認中の操作。null なら閉じている
  const [roleTarget, setRoleTarget] = useState<{ user: AdminUser; field: 'is_admin' | 'is_staff' } | null>(null)
  const [notice, setNotice] = useState('')
  const [schoolId, setSchoolId] = useState<number | undefined>(undefined)
  // 担当校を持つ管理者(先生)かどうか。true のとき管理者権限の変更ボタンを出さない(#1157)。
  // null は「まだ分からない」。取得に失敗したときも安全側の true へ倒すので、
  // ボタンを出す条件は restricted === false だけになる。false 初期値だと、
  // 取得が失敗した瞬間に教員へ権限変更ボタンが出ていた(#1448)。
  const [restricted, setRestricted] = useState<boolean | null>(null)
  const [accessError, setAccessError] = useState<string | null>(null)

  useEffect(() => {
    let cancelled = false
    const load = async () => {
      try {
        const access = await getAdminSchoolAccess()
        if (!cancelled) setRestricted(access.restricted)
      } catch {
        if (cancelled) return
        setAccessError('権限情報の取得に失敗しました')
        setRestricted(true)
      }
    }
    void load()
    return () => {
      cancelled = true
    }
  }, [])

  useEffect(() => {
    let cancelled = false
    const timer = setTimeout(async () => {
      setError('')
      const params = new URLSearchParams({
        limit: String(rowsPerPage),
        offset: String(page * rowsPerPage),
      })
      if (query.trim()) params.set('q', query.trim())
      if (schoolId !== undefined) params.set('school_id', String(schoolId))

      try {
        const data = await adminFetchJson<{ users?: AdminUser[]; total?: number }>(
          `/api/admin/users?${params}`,
          { headers: authService.getAdminFetchHeaders() },
          'ユーザー一覧の取得に失敗しました',
        )
        if (cancelled) return
        const nextUsers = data?.users || []
        const nextTotal = data?.total ?? 0
        // 他の管理者が先に消した場合も含め、今のページが範囲外なら最終ページで取り直す
        const lastPage = Math.max(0, Math.ceil(nextTotal / rowsPerPage) - 1)
        if (page > lastPage) {
          setPage(lastPage)
          return
        }
        setUsers(nextUsers)
        setTotal(nextTotal)
        setLoaded(true)
        setLoadError('')
        setReloading(false)
      } catch (e) {
        if (cancelled) return
        setLoadError(toAdminErrorMessage(e))
        setReloading(false)
      }
    }, query ? 400 : 0)
    return () => { cancelled = true; clearTimeout(timer) }
  }, [page, rowsPerPage, query, schoolId, reloadKey])

  const patchUser = async (user: AdminUser, body: Record<string, unknown>, doneMessage: string) => {
    const admin = authService.getStoredUser()
    if (!admin?.email) {
      setRoleTarget(null)
      return
    }
    setLoading(true)
    setError('')
    setNotice('')
    try {
      const data = await adminFetchJson<AdminUser>(
        `/api/admin/users/${user.id}`,
        {
          method: 'PUT',
          headers: { ...authService.getAdminFetchHeaders(), 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        },
        '権限更新に失敗しました',
      )
      setUsers((prev) => prev.map((item) => (item.id === user.id ? { ...item, ...data } : item)))
      setNotice(doneMessage)
    } catch (e) {
      setError(toAdminErrorMessage(e))
    } finally {
      setLoading(false)
      setRoleTarget(null)
    }
  }

  // 付与・剥奪は確認ダイアログで確定するまで実行しない
  const roleText = (user: AdminUser, field: 'is_admin' | 'is_staff') => {
    const granted = field === 'is_admin' ? user.is_admin : !!user.is_staff
    const name = field === 'is_admin' ? '管理者権限' : '職員権限'
    return { granted, name }
  }
  const handleConfirmRole = ({ user, field }: { user: AdminUser; field: 'is_admin' | 'is_staff' }) => {
    const { granted, name } = roleText(user, field)
    return patchUser(
      user,
      { [field]: !granted },
      granted ? `${user.email} の${name}を外しました` : `${user.email} に${name}を付与しました`,
    )
  }

  // 完全削除は確認ダイアログで確定するまで実行しない
  const handleDeleteUser = async (user: AdminUser) => {
    setLoading(true)
    setError('')
    try {
      await adminFetchJson(
        `/api/admin/users/${user.id}`,
        { method: 'DELETE', headers: authService.getAdminFetchHeaders() },
        'ユーザー削除に失敗しました',
      )
      // 取り直しの結果が範囲外なら、取得側が最終ページへ戻す。削除した行は出さない
      setReloading(true)
      setReloadKey((k) => k + 1)
    } catch (e) {
      setError(toAdminErrorMessage(e))
    } finally {
      setLoading(false)
      setDeleteTarget(null)
    }
  }

  // 同じ条件で取り直す。取り直している間は Skeleton を出す（エラーのまま押せる状態にしない）
  const handleRetryLoad = () => {
    setReloading(true)
    setReloadKey((k) => k + 1)
  }

  const handleQueryChange = (value: string) => {
    setQuery(value)
    setPage(0) // 検索時はページを先頭に戻す
  }

  const handleChangePage = (_: unknown, newPage: number) => setPage(newPage)

  const handleChangeRowsPerPage = (e: React.ChangeEvent<HTMLInputElement>) => {
    setRowsPerPage(parseInt(e.target.value, 10))
    setPage(0)
  }

  return (
    <PageContainer maxWidth={ADMIN_PAGE_WIDTH.standard}>
      <AdminPageHeader
        title="ユーザー管理"
        description="管理者権限の付与やユーザー情報の確認を行います。"
        backHref="/admin"
      />

      <ErrorAlert error={error} />

      {notice && (
        <Alert severity="success" sx={{ mb: 2 }} onClose={() => setNotice('')}>
          {notice}
        </Alert>
      )}

      {accessError && (
        <Alert severity="warning" sx={{ mb: 2 }}>
          {accessError}
        </Alert>
      )}

      {restricted === null && !accessError && (
        <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
          権限を確認しています…
        </Typography>
      )}

      <AdminPanel title="検索" sx={{ mb: 3 }}>
        <AdminPanelBody>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
            <TextField
              label="検索 (メール/名前/学校名)"
              value={query}
              onChange={(e) => handleQueryChange(e.target.value)}
              fullWidth
            />
            <SchoolFilterSelect value={schoolId} onChange={(id) => { setSchoolId(id); setPage(0) }} />
          </Stack>
        </AdminPanelBody>
      </AdminPanel>

      <AdminPanel title="ユーザー一覧">
        <AdminPanelBody>
          {reloading ? (
            <ListSkeleton rows={3} label="ユーザーを読み込み中" />
          ) : loadError ? (
            <Alert
              severity="error"
              action={
                <Button color="inherit" size="small" onClick={handleRetryLoad}>
                  再読み込み
                </Button>
              }
            >
              <AlertTitle>ユーザー一覧を取得できませんでした</AlertTitle>
              <span>{loadError}</span>
            </Alert>
          ) : !loaded ? (
            <ListSkeleton rows={3} label="ユーザーを読み込み中" />
          ) : users.length === 0 ? (
            <Typography variant="body2" color="text.secondary">
              該当するユーザーがいません。
            </Typography>
          ) : (
            <>
              <AdminTableWrapper>
                  <TableHead>
                    <TableRow>
                      <TableCell>ユーザー</TableCell>
                      <TableCell>区分</TableCell>
                      <TableCell>学校名</TableCell>
                      <TableCell>権限</TableCell>
                      <TableCell>更新日時</TableCell>
                      <TableCell align="right">操作</TableCell>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {users.map((user) => (
                      <TableRow key={user.id}>
                        <TableCell>
                          <Typography variant="subtitle2" fontWeight="bold">
                            {user.name}
                          </Typography>
                          <Typography variant="caption" color="text.secondary">
                            {user.email}
                          </Typography>
                        </TableCell>
                        <TableCell>{user.target_level || '未設定'}</TableCell>
                        <TableCell>{user.school_name || '未設定'}</TableCell>
                        <TableCell>
                          <Chip
                            label={user.is_admin ? '管理者' : user.is_staff ? '職員' : user.is_guest ? 'ゲスト' : '一般'}
                            size="small"
                            color={user.is_admin ? 'success' : user.is_staff ? 'info' : 'default'}
                          />
                        </TableCell>
                        <TableCell>{formatAdminTimestamp(user.updated_at)}</TableCell>
                        <TableCell align="right">
                          <Stack direction="row" spacing={1} justifyContent="flex-end">
                            {/* 担当校を持つ管理者(先生)は is_admin を変更できない(#1157)。
                                押せば必ず403になるボタンを出さない */}
                            {restricted === false && (
                              <>
                                <Button
                                  size="small"
                                  variant="outlined"
                                  disabled={loading}
                                  onClick={() => setRoleTarget({ user, field: 'is_admin' })}
                                >
                                  {user.is_admin ? '管理者権限を外す' : '管理者にする'}
                                </Button>
                                {/* 職員(学校運営・教員業務)ロールの付与。管理者とは独立に判定される(#1681) */}
                                <Button
                                  size="small"
                                  variant="outlined"
                                  disabled={loading}
                                  onClick={() => setRoleTarget({ user, field: 'is_staff' })}
                                >
                                  {user.is_staff ? '職員を外す' : '職員にする'}
                                </Button>
                              </>
                            )}
                            <Button
                              size="small"
                              variant="outlined"
                              color="error"
                              disabled={loading}
                              onClick={() => setDeleteTarget(user)}
                            >
                              削除
                            </Button>
                          </Stack>
                        </TableCell>
                      </TableRow>
                    ))}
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

      <ConfirmDialog
        open={deleteTarget !== null}
        title="ユーザーを完全削除"
        message={deleteTarget ? `${deleteTarget.email} を完全削除します。履歴書・面接動画を含む個人データは復元できません。よろしいですか？` : ''}
        confirmLabel="完全削除する"
        destructive
        onConfirm={async () => {
          if (deleteTarget) await handleDeleteUser(deleteTarget)
        }}
        onCancel={() => setDeleteTarget(null)}
      />

      {roleTarget && (() => {
        const { granted, name } = roleText(roleTarget.user, roleTarget.field)
        return (
          <ConfirmDialog
            open
            title={granted ? `${name}を外す` : `${name}を付与`}
            message={
              granted
                ? `${roleTarget.user.email} の${name}を外します。${roleTarget.field === 'is_admin' ? '管理画面の操作ができなくなります。' : '担当校の管理画面が見られなくなります。'}よろしいですか？`
                : `${roleTarget.user.email} に${name}を付与します。${roleTarget.field === 'is_admin' ? '管理画面のすべての操作ができるようになります。' : '担当校の範囲だけ管理画面で見られるようになります。担当校がなければ何も表示されません。'}よろしいですか？`
            }
            confirmLabel={granted ? '外す' : '付与する'}
            destructive={granted}
            onConfirm={() => handleConfirmRole(roleTarget)}
            onCancel={() => setRoleTarget(null)}
          />
        )
      })()}
    </PageContainer>
  )
}

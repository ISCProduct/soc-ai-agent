'use client'

import { useCallback, useEffect, useState } from 'react'
import {
  Alert,
  AlertTitle,
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  Paper,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableRow,
  TextField,
  Typography,
} from '@mui/material'
import { PageContainer } from '@/components/admin/PageContainer'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { PageLoading } from '@/components/common/PageLoading'
import { MarkLabel } from '@/components/company-portal/MarkLabel'
import { jobPublishMark } from '@/lib/company/marks'
import { useCompanyPortalAuth } from '@/lib/company/use-company-portal-auth'
import { CompanyPortalAuthError } from '@/components/company-portal/CompanyPortalAuthError'
import { companyJobService, isPublished, type CompanyJob, type JobInput } from '@/lib/company/jobs'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'

const EMPTY_FORM: JobInput = {
  title: '',
  description: '',
  work_location: '',
  employment_type: '',
  min_salary: 0,
  max_salary: 0,
  remote_option: false,
}

export default function CompanyPortalJobsPage() {
  const [loading, setLoading] = useState(true)
  const [isOwner, setIsOwner] = useState(false)
  const [jobs, setJobs] = useState<CompanyJob[]>([])
  const [companyPublished, setCompanyPublished] = useState(true)
  // 操作（公開の切り替えなど）の失敗。一覧は消さない
  const [error, setError] = useState('')
  // 一覧の取得の失敗（SOCAIAGENT-1015）。このときは「求人がまだありません」も古い一覧も出さず、再読み込みだけを出す
  const [loadError, setLoadError] = useState('')
  const [retrying, setRetrying] = useState(false)
  const [saving, setSaving] = useState(false)

  const [dialogOpen, setDialogOpen] = useState(false)
  const [confirmOpen, setConfirmOpen] = useState(false)
  const [deleteError, setDeleteError] = useState('')
  // 保存の失敗はダイアログの中に出す（ページ上部の error だとダイアログの裏に隠れる）
  const [saveError, setSaveError] = useState('')
  const [editingId, setEditingId] = useState<number | null>(null)
  const [form, setForm] = useState<JobInput>(EMPTY_FORM)
  const editingJobTitle = jobs.find((job) => job.id === editingId)?.title.trim() || 'この求人'

  const load = useCallback(async () => {
    try {
      const res = await companyJobService.list()
      setJobs(res.jobs)
      setCompanyPublished(res.companyPublished)
      setLoadError('')
      // 取り直せたら、前の操作の失敗も消す（今までどおり。SOCAIAGENT-785）
      setError('')
    } catch (e) {
      setLoadError((e instanceof Error && e.message) || '時間をおいて再読み込みしてください。')
    }
  }, [])

  const retryLoad = async () => {
    setRetrying(true)
    try {
      await load()
    } finally {
      setRetrying(false)
    }
  }

  const auth = useCompanyPortalAuth()
  const me = auth.status === 'ready' ? auth.me : null
  useEffect(() => {
    if (!me) return
    setIsOwner(me.role === 'owner')
    void load().finally(() => setLoading(false))
  }, [me, load])

  const openCreate = () => {
    setEditingId(null)
    setForm(EMPTY_FORM)
    setSaveError('')
    setDialogOpen(true)
  }

  const openEdit = (job: CompanyJob) => {
    setEditingId(job.id)
    setForm({
      title: job.title,
      description: job.description,
      job_url: job.job_url,
      min_salary: job.min_salary,
      max_salary: job.max_salary,
      employment_type: job.employment_type,
      work_location: job.work_location,
      remote_option: job.remote_option,
    })
    setSaveError('')
    setDialogOpen(true)
  }

  const remove = async () => {
    if (editingId === null) return
    const removedID = editingId
    setSaving(true)
    setDeleteError('')
    try {
      await companyJobService.remove(removedID)
      setConfirmOpen(false)
      setDialogOpen(false)
      // 再取得が失敗しても、消した求人を操作できる状態で残さない。
      setJobs((current) => current.filter((job) => job.id !== removedID))
      try {
        const res = await companyJobService.list()
        setJobs(res.jobs)
        setCompanyPublished(res.companyPublished)
        setLoadError('')
        setError('')
      } catch (e) {
        const detail = (e instanceof Error && e.message) || '時間をおいて再読み込みしてください。'
        setLoadError(`${detail} 削除は完了しています。`)
      }
    } catch (e) {
      setDeleteError((e instanceof Error && e.message) || '求人を削除できませんでした')
    } finally {
      setSaving(false)
    }
  }

  const save = async () => {
    setSaving(true)
    setSaveError('')
    try {
      if (editingId === null) {
        await companyJobService.create(form)
      } else {
        await companyJobService.update(editingId, form)
      }
      setDialogOpen(false)
      await load()
    } catch (e) {
      setSaveError(e instanceof Error ? e.message : '保存できませんでした')
    } finally {
      setSaving(false)
    }
  }

  const togglePublish = async (job: CompanyJob) => {
    setSaving(true)
    try {
      const res = await companyJobService.setPublished(job.id, !isPublished(job))
      setCompanyPublished(res.companyPublished)
      await load()
    } catch (e) {
      // 企業本体が未公開のときはここに理由が出る。
      setError(e instanceof Error ? e.message : '公開状態を変更できませんでした')
    } finally {
      setSaving(false)
    }
  }

  if (auth.status === 'error') {
    return (
      <PageContainer maxWidth={1080}>
        <Typography variant="h4" component="h1" fontWeight="bold" sx={{ mb: 3 }}>
          求人
        </Typography>
        <CompanyPortalAuthError message={auth.message} retry={auth.retry} />
      </PageContainer>
    )
  }

  if (auth.status === 'loading' || loading) {
    return (
      <PageContainer maxWidth={1080}>
        <Typography variant="h4" component="h1" fontWeight="bold" sx={{ mb: 3 }}>
          求人
        </Typography>
        <ListSkeleton rows={3} label="求人を読み込み中" />
      </PageContainer>
    )
  }

  return (
    <PageContainer maxWidth={1080}>
      <Stack
        direction="row"
        alignItems="center"
        justifyContent="space-between"
        flexWrap="wrap"
        useFlexGap
        spacing={1}
        sx={{ mb: 1 }}
      >
        <Typography variant="h4" component="h1" fontWeight="bold">
          求人
        </Typography>
        {isOwner && (
          <Button variant="contained" onClick={openCreate}>
            求人を作る
          </Button>
        )}
      </Stack>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 3 }}>
        公開した求人は学生の企業詳細に表示されます。不要な求人は編集から削除できます。
      </Typography>

      {error && (
        <Alert severity="error" sx={{ mb: 2 }}>
          {error}
        </Alert>
      )}
      {loadError && (
        <Alert
          severity="error"
          sx={{ mb: 2 }}
          action={
            <Button color="inherit" size="small" disabled={retrying} onClick={() => void retryLoad()}>
              再読み込み
            </Button>
          }
        >
          <AlertTitle>求人を取得できませんでした</AlertTitle>
          <span>{loadError}</span>
        </Alert>
      )}

      {!companyPublished && (
        <Alert severity="warning" sx={{ mb: 2 }}>
          企業情報がまだ公開されていません。求人を公開しても学生には表示されない場合があります。
          企業情報の公開については運営にお問い合わせください。
        </Alert>
      )}

      {/* 取得に失敗したときは「求人がまだありません」と誤解させない。古い一覧も出さない */}
      {loadError ? null : jobs.length === 0 ? (
        <Paper
          elevation={0}
          sx={{ border: '1px solid', borderColor: 'divider', borderRadius: '4px' }}
        >
          <EmptyState
            title="求人がまだありません"
            description="求人がないと学生からの応募は発生しません。職種名だけで作成できます。"
            titleComponent="h2"
            action={
              isOwner ? (
                <Button variant="contained" onClick={openCreate}>
                  求人を作る
                </Button>
              ) : (
                <Typography variant="body2" color="text.secondary">
                  求人の作成は管理者のみ行えます。
                </Typography>
              )
            }
          />
        </Paper>
      ) : (
        <Paper
          elevation={0}
          sx={{ border: '1px solid', borderColor: 'divider', borderRadius: '4px', overflowX: 'auto' }}
        >
          <Table size="small">
            <TableHead>
              <TableRow>
                <TableCell>職種名</TableCell>
                <TableCell>勤務地</TableCell>
                <TableCell>年収</TableCell>
                <TableCell>状態</TableCell>
                {isOwner && <TableCell>操作</TableCell>}
              </TableRow>
            </TableHead>
            <TableBody>
              {jobs.map((job) => (
                <TableRow key={job.id} hover>
                  <TableCell>{job.title}</TableCell>
                  <TableCell>{job.work_location || '—'}</TableCell>
                  <TableCell>
                    {job.min_salary || job.max_salary
                      ? `${job.min_salary || '—'} 〜 ${job.max_salary || '—'} 万円`
                      : '—'}
                  </TableCell>
                  <TableCell>
                    <MarkLabel {...jobPublishMark(isPublished(job))} />
                  </TableCell>
                  {isOwner && (
                    <TableCell>
                      <Stack direction="row" spacing={1}>
                        <Button size="small" variant="outlined" onClick={() => openEdit(job)}>
                          編集
                        </Button>
                        <Button
                          size="small"
                          variant="outlined"
                          disabled={saving}
                          onClick={() => void togglePublish(job)}
                        >
                          {isPublished(job) ? '非公開にする' : '公開する'}
                        </Button>
                      </Stack>
                    </TableCell>
                  )}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Paper>
      )}

      <Dialog open={dialogOpen} onClose={() => { if (!saving) setDialogOpen(false) }} fullWidth maxWidth="sm" aria-labelledby="portal-job-form-title">
        <DialogTitle id="portal-job-form-title">{editingId === null ? '求人を作る' : '求人を編集'}</DialogTitle>
        <DialogContent>
          {saveError && (
            <Alert severity="error" sx={{ mt: 1 }}>
              {saveError}
            </Alert>
          )}
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField
              label="職種名"
              required
              fullWidth
              value={form.title}
              onChange={(e) => setForm({ ...form, title: e.target.value })}
            />
            <TextField
              label="仕事内容"
              fullWidth
              multiline
              minRows={3}
              value={form.description ?? ''}
              onChange={(e) => setForm({ ...form, description: e.target.value })}
            />
            <TextField
              label="勤務地"
              fullWidth
              value={form.work_location ?? ''}
              onChange={(e) => setForm({ ...form, work_location: e.target.value })}
            />
            <TextField
              label="雇用形態"
              fullWidth
              value={form.employment_type ?? ''}
              onChange={(e) => setForm({ ...form, employment_type: e.target.value })}
            />
            <Stack direction="row" spacing={2}>
              <TextField
                label="最低年収（万円）"
                type="number"
                fullWidth
                value={form.min_salary ?? 0}
                onChange={(e) => setForm({ ...form, min_salary: Number(e.target.value) })}
              />
              <TextField
                label="最高年収（万円）"
                type="number"
                fullWidth
                value={form.max_salary ?? 0}
                onChange={(e) => setForm({ ...form, max_salary: Number(e.target.value) })}
              />
            </Stack>
            <FormControlLabel
              control={
                <Switch
                  checked={form.remote_option ?? false}
                  onChange={(e) => setForm({ ...form, remote_option: e.target.checked })}
                />
              }
              label="リモート可"
            />
            <Typography variant="caption" color="text.secondary">
              作成した求人は下書きになります。公開は一覧から行ってください。
            </Typography>
          </Stack>
        </DialogContent>
        <DialogActions sx={{ justifyContent: 'space-between', px: 3, pb: 2 }}>
          {editingId !== null ? (
            <Button
              color="error"
              disabled={saving}
              onClick={() => {
                setDeleteError('')
                setConfirmOpen(true)
              }}
            >
              この求人を削除
            </Button>
          ) : (
            <span />
          )}
          <Stack direction="row" spacing={1}>
            <Button disabled={saving} onClick={() => { if (!saving) setDialogOpen(false) }}>キャンセル</Button>
            <Button
              variant="contained"
              disabled={saving || !form.title.trim()}
              onClick={() => void save()}
            >
              保存
            </Button>
          </Stack>
        </DialogActions>
      </Dialog>

      <ConfirmDialog
        open={confirmOpen}
        title="求人を削除"
        message={`「${editingJobTitle}」を削除します。学生の企業詳細からも消えます。削除した求人は元に戻せません。`}
        confirmLabel="削除する"
        destructive
        busy={saving}
        error={deleteError}
        onConfirm={remove}
        onCancel={() => setConfirmOpen(false)}
      />
    </PageContainer>
  )
}

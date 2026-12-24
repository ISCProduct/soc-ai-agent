'use client'

import { FormEvent, useCallback, useEffect, useState } from 'react'
import { useRouter } from 'next/navigation'
import {
  Alert,
  AlertTitle,
  Box,
  Button,
  Paper,
  Stack,
  TextField,
  Typography,
} from '@mui/material'
import { PageContainer } from '@/components/admin/PageContainer'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { companyAuthService } from '@/lib/company/auth'
import { companyScoutService, type ScoutTemplate } from '@/lib/company/scouts'

export default function CompanyPortalScoutTemplatesPage() {
  const router = useRouter()
  const [loading, setLoading] = useState(true)
  const [items, setItems] = useState<ScoutTemplate[]>([])
  // 一覧の取得の失敗（SOCAIAGENT-1015）。このときは「まだテンプレートがありません」も古い一覧も出さず、再読み込みだけを出す
  const [loadError, setLoadError] = useState('')
  const [retrying, setRetrying] = useState(false)
  const [title, setTitle] = useState('')
  const [body, setBody] = useState('')
  const [editingId, setEditingId] = useState<number | null>(null)
  const [formError, setFormError] = useState('')
  // 閉じるアニメーションの間も削除対象の名前を保持する。
  const [deleteTarget, setDeleteTarget] = useState<ScoutTemplate | null>(null)
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [refreshingAfterDelete, setRefreshingAfterDelete] = useState(false)
  const [deleteError, setDeleteError] = useState('')

  const load = useCallback(async (afterDelete = false) => {
    try {
      const res = await companyScoutService.listTemplates()
      setItems(res.items)
      setLoadError('')
    } catch (e) {
      const detail = (e instanceof Error && e.message) || '時間をおいて再読み込みしてください。'
      setLoadError(afterDelete ? `${detail} 削除は完了しています。` : detail)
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

  useEffect(() => {
    if (!companyAuthService.getStoredUser()) {
      router.replace('/company-portal/sign-in')
      return
    }
    load().finally(() => setLoading(false))
  }, [router, load])

  const resetForm = () => {
    setTitle('')
    setBody('')
    setEditingId(null)
    setFormError('')
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (saving || refreshingAfterDelete) return
    if (!title.trim()) {
      setFormError('タイトルは必須です')
      return
    }
    if (!body.trim()) {
      setFormError('本文は必須です')
      return
    }
    setSaving(true)
    setFormError('')
    try {
      if (editingId) {
        await companyScoutService.updateTemplate(editingId, title, body)
      } else {
        await companyScoutService.createTemplate(title, body)
      }
      resetForm()
      await load()
    } catch (err) {
      setFormError(err instanceof Error ? err.message : '保存に失敗しました')
    } finally {
      setSaving(false)
    }
  }

  const remove = async () => {
    if (!deleteConfirmOpen || !deleteTarget) return
    const id = deleteTarget.id
    setDeleteError('')
    try {
      await companyScoutService.deleteTemplate(id)
    } catch (error) {
      setDeleteError((error instanceof Error && error.message) || 'テンプレートを削除できませんでした')
      return
    }
    if (editingId === id) resetForm()
    setItems((current) => current.filter((item) => item.id !== id))
    setRefreshingAfterDelete(true)
    setDeleteConfirmOpen(false)
    await load(true)
    setRefreshingAfterDelete(false)
  }

  if (loading) {
    return (
      <PageContainer maxWidth={800}>
        <Typography variant="h4" component="h1" fontWeight="bold" sx={{ mb: 3 }}>
          スカウトテンプレート
        </Typography>
        <ListSkeleton rows={3} label="テンプレートを読み込み中" />
      </PageContainer>
    )
  }

  return (
    <PageContainer maxWidth={800}>
      <Typography variant="h4" component="h1" fontWeight="bold" gutterBottom>
        スカウトテンプレート
      </Typography>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 3 }}>
        {'{{学生名}}'} と {'{{企業名}}'} は送信時に自動で入ります。
      </Typography>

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
          <AlertTitle>テンプレートを取得できませんでした</AlertTitle>
          <span>{loadError}</span>
        </Alert>
      )}

      <Box component="form" onSubmit={submit} sx={{ mb: 4 }}>
        <Stack spacing={2}>
          {formError && <Alert severity="error">{formError}</Alert>}
          <TextField
            label="タイトル"
            required
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            inputProps={{ maxLength: 80 }}
          />
          <TextField
            label="本文"
            required
            multiline
            minRows={5}
            value={body}
            onChange={(e) => setBody(e.target.value)}
            helperText="例: {{学生名}} さんへ。{{企業名}}の採用担当です。"
          />
          <Stack direction="row" spacing={1}>
            <Button type="submit" variant="contained" disabled={saving || refreshingAfterDelete}>
              {saving ? '保存中…' : editingId ? 'テンプレートを更新' : 'テンプレートを保存'}
            </Button>
            {editingId && (
              <Button type="button" onClick={resetForm}>
                新規作成に戻る
              </Button>
            )}
          </Stack>
        </Stack>
      </Box>

      {/* 取得に失敗したときは「まだテンプレートがありません」と誤解させない。古い一覧も出さない */}
      {loadError ? null : items.length === 0 ? (
        <Paper variant="outlined">
          <EmptyState
            title="まだテンプレートがありません"
            description="上のフォームから1件保存すると、学生詳細から送信時に選べます。"
            titleComponent="h2"
          />
        </Paper>
      ) : (
        <Stack spacing={1.5}>
          {items.map((t) => (
            <Paper key={t.id} variant="outlined" sx={{ p: 2 }}>
              <Typography fontWeight="bold">{t.title}</Typography>
              <Typography variant="body2" color="text.secondary" sx={{ whiteSpace: 'pre-wrap', mt: 1 }}>
                {t.body}
              </Typography>
              <Stack direction="row" spacing={1} sx={{ mt: 1.5 }}>
                <Button
                  size="small"
                  onClick={() => {
                    setEditingId(t.id)
                    setTitle(t.title)
                    setBody(t.body)
                  }}
                >
                  この文面を編集
                </Button>
                <Button
                  size="small"
                  color="error"
                  disabled={saving || refreshingAfterDelete}
                  onClick={() => {
                    setDeleteError('')
                    setDeleteTarget(t)
                    setDeleteConfirmOpen(true)
                  }}
                >
                  削除
                </Button>
              </Stack>
            </Paper>
          ))}
        </Stack>
      )}

      <ConfirmDialog
        open={deleteConfirmOpen}
        title="スカウトテンプレートを削除"
        message={`「${deleteTarget?.title ?? ''}」を削除します。送信済みの文面は残ります。`}
        confirmLabel="削除する"
        destructive
        error={deleteError}
        onConfirm={remove}
        onCancel={() => setDeleteConfirmOpen(false)}
      />
    </PageContainer>
  )
}

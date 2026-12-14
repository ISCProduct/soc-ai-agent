'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import {
  AlertTitle,
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Link,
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
import NextLink from 'next/link'
import { authService } from '@/lib/auth'
import { Alert } from '@/components/common/Alert'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'

export type SAMLStatus = 'disabled' | 'testing' | 'enabled'

export type OrganizationSchool = {
  id: number
  organization_id: number
  name: string
  status: string
  interview_video_retention_days: number | null
  saml_status: SAMLStatus
}

const SAML_LABEL: Record<SAMLStatus, string> = {
  disabled: '使わない',
  testing: 'テスト中',
  enabled: '有効',
}

const NAME_MAX = 255

type ListState =
  | { kind: 'loading' }
  | { kind: 'error' }
  | { kind: 'ready'; schools: OrganizationSchool[] }

/**
 * 学園の学校一覧を読む。後から届いた古い応答で一覧を上書きしないよう、読み込みごとに番号を振る。
 */
export function useOrganizationSchools(organizationId: string) {
  const [state, setState] = useState<ListState>({ kind: 'loading' })
  const generation = useRef(0)

  const reload = useCallback(() => {
    const current = ++generation.current
    setState({ kind: 'loading' })
    fetch(`/api/admin/schools?organization_id=${encodeURIComponent(organizationId)}&limit=100`, {
      headers: authService.getAdminFetchHeaders(),
    })
      .then(async (res) => {
        if (!res.ok) throw new Error('failed')
        const data = (await res.json()) as { schools?: OrganizationSchool[] }
        if (current !== generation.current) return
        setState({ kind: 'ready', schools: data.schools ?? [] })
      })
      .catch(() => {
        if (current === generation.current) setState({ kind: 'error' })
      })
  }, [organizationId])

  useEffect(() => {
    reload()
    return () => {
      // アンマウント・学園の切り替え後に届いた応答を捨てる
      generation.current++
    }
  }, [reload])

  // 追加・名前変更の結果を一覧へ反映する（読み直さないので、読み込み中の応答とは競合しない）
  const upsert = useCallback((school: OrganizationSchool) => {
    setState((prev) => {
      if (prev.kind !== 'ready') return prev
      const exists = prev.schools.some((s) => s.id === school.id)
      return {
        kind: 'ready',
        schools: exists ? prev.schools.map((s) => (s.id === school.id ? school : s)) : [...prev.schools, school],
      }
    })
  }, [])

  return { state, reload, upsert }
}

function retentionLabel(days: number | null): string {
  return days == null ? '期限なし' : `${days}日`
}

type DialogTarget = { mode: 'add' } | { mode: 'edit'; school: OrganizationSchool }

type SchoolDialogProps = {
  target: DialogTarget
  organizationId: string
  organizationName: string
  onClose: () => void
  onSaved: (school: OrganizationSchool) => void
}

function SchoolDialog({ target, organizationId, organizationName, onClose, onSaved }: SchoolDialogProps) {
  const editing = target.mode === 'edit' ? target.school : null
  const [name, setName] = useState(editing?.name ?? '')
  const [fieldError, setFieldError] = useState('')
  const [failed, setFailed] = useState(false)
  const [saving, setSaving] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)
  const verb = editing ? '保存' : '追加'

  const submit = async () => {
    const trimmed = name.trim()
    setFailed(false)
    if (!trimmed) {
      setFieldError('学校名を入力してください。')
      inputRef.current?.focus()
      return
    }
    if ([...trimmed].length > NAME_MAX) {
      setFieldError(`学校名は${NAME_MAX}文字以内で入力してください。`)
      inputRef.current?.focus()
      return
    }
    if (editing && trimmed === editing.name) {
      onClose()
      return
    }
    setFieldError('')
    setSaving(true)
    try {
      const res = await fetch(editing ? `/api/admin/schools/${editing.id}` : '/api/admin/schools', {
        method: editing ? 'PUT' : 'POST',
        headers: { ...authService.getAdminFetchHeaders(), 'Content-Type': 'application/json' },
        body: JSON.stringify(editing ? { name: trimmed } : { organization_id: Number(organizationId), name: trimmed }),
      })
      const data = (await res.json().catch(() => ({}))) as Partial<OrganizationSchool> & { error?: unknown }
      if (res.ok) {
        onSaved({
          ...(editing ?? { interview_video_retention_days: 90 }),
          ...data,
          // 一覧の SAML の状態は名前変更で変わらない。新しい学校はまだ設定が無い
          saml_status: editing?.saml_status ?? 'disabled',
        } as OrganizationSchool)
        return
      }
      if ((res.status === 400 || res.status === 409) && typeof data.error === 'string') {
        // 入力の誤り（空・長すぎ・同名）は欄の下に出し、入力値は残す
        setFieldError(data.error)
        inputRef.current?.focus()
        return
      }
      setFailed(true)
    } catch {
      setFailed(true)
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog
      open
      // 保存中に閉じると、応答の反映先が無くなる
      onClose={saving ? undefined : onClose}
      fullWidth
      maxWidth="sm"
      aria-labelledby="school-dialog-title"
    >
      <DialogTitle id="school-dialog-title">{editing ? '学校を編集' : '学校を追加'}</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          <Typography variant="body2" color="text.secondary">
            {editing ? `${organizationName} ／ ${editing.name}` : `${organizationName} の下に学校を追加します。`}
          </Typography>
          {failed && (
            <Alert severity="error">
              <AlertTitle>{`学校を${verb}できませんでした`}</AlertTitle>
              通信が切れたか、サーバーで問題が起きました。入力した内容は残っています。
            </Alert>
          )}
          {!editing && (
            <TextField
              label="学園"
              value={organizationName}
              disabled
              helperText="開いている学園に追加します。学園は変えられません。"
            />
          )}
          <TextField
            label="学校名"
            required
            value={name}
            onChange={(e) => setName(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.nativeEvent.isComposing) void submit()
            }}
            inputRef={inputRef}
            disabled={saving}
            error={Boolean(fieldError)}
            helperText={
              fieldError ||
              (editing
                ? '保存すると、学生・先生の画面に出る学校名も変わります。'
                : '学生が登録時に入れる学校名と同じ表記にすると、自動で紐づきます。')
            }
            autoFocus
          />
          {!editing && (
            <Typography variant="body2" color="text.secondary">
              追加すると「有効」・面接動画の保持期間「90日」で作られます。保持期間はあとから学校の管理者が変えられます。
            </Typography>
          )}
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2 }}>
        <Button onClick={onClose} disabled={saving}>
          キャンセル
        </Button>
        <Button variant="contained" onClick={() => void submit()} disabled={saving}>
          {saving ? `${verb}しています…` : failed ? `もう一度${verb}する` : editing ? '保存する' : '学校を追加'}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

type Props = {
  organizationId: string
  organizationName: string
}

/**
 * 学園の編集画面の「学校」欄（SOCAIAGENT-984）。システム管理者専用の画面に置く。
 * 一覧・追加・名前の変更を行い、各行から学校ごとの SAML 設定を開ける。
 */
export function OrganizationSchoolsSection({ organizationId, organizationName }: Props) {
  const { state, reload, upsert } = useOrganizationSchools(organizationId)
  const [dialog, setDialog] = useState<DialogTarget | null>(null)
  const [notice, setNotice] = useState<{ title: string; body?: string } | null>(null)
  const sectionRef = useRef<HTMLElement>(null)

  // SAML の画面の「学校を登録する」から #schools で来たら、読み込み後にこの欄を見せる
  useEffect(() => {
    if (state.kind === 'loading' || window.location.hash !== '#schools') return
    sectionRef.current?.scrollIntoView?.({ block: 'start' })
  }, [state.kind])

  const openAdd = () => {
    setNotice(null)
    setDialog({ mode: 'add' })
  }

  const handleSaved = (school: OrganizationSchool) => {
    const target = dialog
    upsert(school)
    setDialog(null)
    setNotice(
      target?.mode === 'edit'
        ? { title: `「${school.name}」に名前を変えました` }
        : { title: `「${school.name}」を追加しました`, body: '続けて SAML を設定する場合は、一覧の「設定を開く →」から。' }
    )
  }

  const count = state.kind === 'ready' ? `（${state.schools.length}校）` : ''

  return (
    <Box
      component="section"
      id="schools"
      ref={sectionRef}
      aria-labelledby="schools-heading"
      sx={{ border: '1px solid', borderColor: 'divider', borderRadius: 1, bgcolor: 'background.paper', p: { xs: 2, sm: 3 }, scrollMarginTop: 80 }}
    >
      <Stack direction={{ xs: 'column', sm: 'row' }} justifyContent="space-between" alignItems={{ sm: 'center' }} spacing={1.5}>
        <Typography id="schools-heading" component="h2" variant="h6" fontWeight={700}>
          学校{count}
        </Typography>
        {/* 一覧が読めないあいだは押させない（同じ名前を重ねて作るのを防ぐ） */}
        <Button variant="contained" onClick={openAdd} disabled={state.kind !== 'ready'}>
          ＋ 学校を追加
        </Button>
      </Stack>
      <Typography variant="body2" color="text.secondary" sx={{ mt: 1, mb: 2 }}>
        この学園の下にある学校。学生の所属・先生の担当校・SAML の設定は学校ごとに持ちます。
      </Typography>

      {notice && (
        // ボタンを押した結果として後から出す通知なので、読み上げを割り込ませる（components/common/Alert の注意）
        <Alert severity="success" role="alert" onClose={() => setNotice(null)} sx={{ mb: 2 }}>
          <AlertTitle>{notice.title}</AlertTitle>
          {notice.body}
        </Alert>
      )}

      {state.kind === 'loading' && <ListSkeleton rows={3} label="学校を読み込み中" />}

      {state.kind === 'error' && (
        <Stack spacing={2} alignItems="flex-start">
          <Alert severity="error" sx={{ width: '100%' }}>
            <AlertTitle>学校の一覧を読み込めませんでした</AlertTitle>
            通信が切れたか、サーバーで問題が起きました。学園の情報は上の欄で編集できます。
          </Alert>
          <Button variant="outlined" onClick={reload}>
            学校の一覧を再読み込み
          </Button>
        </Stack>
      )}

      {state.kind === 'ready' && state.schools.length === 0 && (
        <Box sx={{ border: '1px dashed', borderColor: 'divider', borderRadius: 1 }}>
          <EmptyState
            title="この学園にはまだ学校がありません"
            titleComponent="h3"
            description="学生の所属・先生の担当校・学校のアカウントでのログイン（SAML）は、学校を追加してから設定できます。"
            action={
              <Button variant="contained" onClick={openAdd}>
                最初の学校を追加
              </Button>
            }
          />
        </Box>
      )}

      {state.kind === 'ready' && state.schools.length > 0 && (
        <TableContainer sx={{ border: '1px solid', borderColor: 'divider', borderRadius: 1, overflowX: 'auto' }}>
          <Table size="small" sx={{ minWidth: 720 }}>
            <TableHead>
              <TableRow>
                <TableCell>学校名</TableCell>
                <TableCell>状態</TableCell>
                <TableCell>学校のアカウントでのログイン</TableCell>
                <TableCell>面接動画の保持期間</TableCell>
                <TableCell>操作</TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {state.schools.map((s) => (
                <TableRow key={s.id}>
                  <TableCell>
                    <Typography variant="body2" fontWeight={700}>
                      {s.name}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      ID {s.id}
                    </Typography>
                  </TableCell>
                  <TableCell>
                    {/* 色だけで伝えないよう、記号と文言を付ける */}
                    {s.status === 'active' ? (
                      <Chip size="small" color="success" variant="outlined" label="● 有効" />
                    ) : (
                      <Chip size="small" variant="outlined" label="停止中" />
                    )}
                  </TableCell>
                  <TableCell>
                    <Stack direction="row" spacing={1} alignItems="center">
                      <Typography variant="body2">{SAML_LABEL[s.saml_status] ?? SAML_LABEL.disabled}</Typography>
                      <Link component={NextLink} href={`/admin/school-saml?school_id=${s.id}`} variant="body2" aria-label={`${s.name} の SAML の設定を開く`}>
                        設定を開く →
                      </Link>
                    </Stack>
                  </TableCell>
                  <TableCell>{retentionLabel(s.interview_video_retention_days)}</TableCell>
                  <TableCell>
                    <Button
                      variant="outlined"
                      size="small"
                      onClick={() => {
                        setNotice(null)
                        setDialog({ mode: 'edit', school: s })
                      }}
                      aria-label={`${s.name} を編集`}
                    >
                      編集
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </TableContainer>
      )}

      {dialog && (
        <SchoolDialog
          target={dialog}
          organizationId={organizationId}
          organizationName={organizationName}
          onClose={() => setDialog(null)}
          onSaved={handleSaved}
        />
      )}
    </Box>
  )
}

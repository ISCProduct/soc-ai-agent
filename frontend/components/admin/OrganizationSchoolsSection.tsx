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
  MenuItem,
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
import { authService } from '@/lib/auth'
import { Alert } from '@/components/common/Alert'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { parseDomains } from '@/components/admin/OrganizationEmailDomainsSection'

export type OrganizationSchool = {
  id: number
  organization_id: number
  name: string
  status: string
  interview_video_retention_days: number | null
  // メールのドメインと契約（SOCAIAGENT-989）。plan が null の学校は学園の契約を引き継ぐ
  email_domains?: string[]
  plan?: SchoolPlan | null
  contract_start_date?: string | null
  contract_end_date?: string | null
}

export type SchoolPlan = 'free' | 'standard' | 'pro'

const PLAN_LABELS: Record<SchoolPlan, string> = { free: 'Free', standard: 'Standard', pro: 'Pro' }
const INHERIT_LABEL = '学園を継承'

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

/** 一覧に出す契約。plan が空の学校は学園の契約を引き継ぐ。 */
function contractLabel(s: OrganizationSchool): string {
  if (!s.plan) return INHERIT_LABEL
  return PLAN_LABELS[s.plan] + (s.contract_end_date ? `（${s.contract_end_date} まで）` : '')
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
  // 契約（編集のときだけ。システム管理者のみがこの画面を開ける）。空のプランは学園を継承
  const [domains, setDomains] = useState((editing?.email_domains ?? []).join('\n'))
  const [plan, setPlan] = useState<SchoolPlan | ''>(editing?.plan ?? '')
  const [startDate, setStartDate] = useState(editing?.contract_start_date ?? '')
  const [endDate, setEndDate] = useState(editing?.contract_end_date ?? '')
  const [fieldError, setFieldError] = useState('')
  const [contractError, setContractError] = useState('')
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
    // 編集では、変えた項目だけを送る（名前だけ変えたときに契約を巻き込まない）
    const changes: Record<string, unknown> = {}
    if (editing) {
      if (trimmed !== editing.name) changes.name = trimmed
      const nextDomains = parseDomains(domains)
      if (nextDomains.join(',') !== (editing.email_domains ?? []).join(',')) changes.email_domains = nextDomains
      if (plan !== (editing.plan ?? '')) changes.plan = plan === '' ? null : plan
      if (startDate !== (editing.contract_start_date ?? '')) changes.contract_start_date = startDate
      if (endDate !== (editing.contract_end_date ?? '')) changes.contract_end_date = endDate
      if (Object.keys(changes).length === 0) {
        onClose()
        return
      }
    }
    const contractChanged = Object.keys(changes).some((k) => k !== 'name')
    setFieldError('')
    setContractError('')
    setSaving(true)
    try {
      const res = await fetch(editing ? `/api/admin/schools/${editing.id}` : '/api/admin/schools', {
        method: editing ? 'PUT' : 'POST',
        headers: { ...authService.getAdminFetchHeaders(), 'Content-Type': 'application/json' },
        body: JSON.stringify(editing ? changes : { organization_id: Number(organizationId), name: trimmed }),
      })
      const data = (await res.json().catch(() => ({}))) as Partial<OrganizationSchool> & { error?: unknown }
      if (res.ok) {
        onSaved({
          ...(editing ?? { interview_video_retention_days: 90 }),
          ...data,
        } as OrganizationSchool)
        return
      }
      if ((res.status === 400 || res.status === 409) && typeof data.error === 'string') {
        // 入力の誤り（空・長すぎ・同名・ドメインの重なりなど）は画面に出し、入力値は残す
        if (contractChanged) {
          setContractError(data.error)
        } else {
          setFieldError(data.error)
          inputRef.current?.focus()
        }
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
          {editing && (
            <>
              <Typography component="h3" variant="subtitle2" fontWeight={700} sx={{ pt: 1 }}>
                メールのドメインと契約
              </Typography>
              <Typography variant="body2" color="text.secondary">
                学生がこの学校のドメインのメールで登録すると、この学校に結び付きます。契約が空の学校は、学園の契約を引き継ぎます。
              </Typography>
              {contractError && (
                <Alert severity="error" role="alert">
                  {contractError}
                </Alert>
              )}
              <TextField
                label="メールのドメイン（複数可）"
                value={domains}
                onChange={(e) => setDomains(e.target.value)}
                multiline
                minRows={2}
                disabled={saving}
                helperText="1行に1つ（例: example.ac.jp）。別の学園のドメインとは重なりません。空なら学園のドメインで判別します"
                slotProps={{ htmlInput: { spellCheck: false, autoComplete: 'off' } }}
              />
              <TextField
                select
                label="契約プラン"
                value={plan}
                onChange={(e) => setPlan(e.target.value as SchoolPlan | '')}
                disabled={saving}
                helperText="「学園を継承」は、学園の契約プランと期間をそのまま使います"
                slotProps={{ select: { displayEmpty: true }, inputLabel: { shrink: true } }}
              >
                <MenuItem value="">{INHERIT_LABEL}</MenuItem>
                <MenuItem value="free">Free</MenuItem>
                <MenuItem value="standard">Standard</MenuItem>
                <MenuItem value="pro">Pro</MenuItem>
              </TextField>
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                <TextField
                  label="契約開始日"
                  type="date"
                  value={startDate}
                  onChange={(e) => setStartDate(e.target.value)}
                  disabled={saving}
                  slotProps={{ inputLabel: { shrink: true } }}
                  fullWidth
                />
                <TextField
                  label="契約終了日"
                  type="date"
                  value={endDate}
                  onChange={(e) => setEndDate(e.target.value)}
                  disabled={saving}
                  slotProps={{ inputLabel: { shrink: true } }}
                  fullWidth
                />
              </Stack>
              <Typography variant="caption" color="text.secondary">
                日付欄を空にすると契約期間の設定を解除します。契約が終了日を過ぎると、学園の契約に戻ります。
              </Typography>
            </>
          )}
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
 * 一覧・追加・名前の変更を行う。
 */
export function OrganizationSchoolsSection({ organizationId, organizationName }: Props) {
  const { state, reload, upsert } = useOrganizationSchools(organizationId)
  const [dialog, setDialog] = useState<DialogTarget | null>(null)
  const [notice, setNotice] = useState<string | null>(null)

  const openAdd = () => {
    setNotice(null)
    setDialog({ mode: 'add' })
  }

  const handleSaved = (school: OrganizationSchool) => {
    const target = dialog
    upsert(school)
    setDialog(null)
    if (target?.mode === 'edit') {
      // 名前を変えたときは名前を、契約・ドメインだけを変えたときはその旨を知らせる
      setNotice(target.school.name !== school.name ? `「${school.name}」に名前を変えました` : `「${school.name}」の設定を保存しました`)
    } else {
      setNotice(`「${school.name}」を追加しました`)
    }
  }

  const count = state.kind === 'ready' ? `（${state.schools.length}校）` : ''

  return (
    <Box
      component="section"
      id="schools"
      aria-labelledby="schools-heading"
      sx={{ border: '1px solid', borderColor: 'divider', borderRadius: 1, bgcolor: 'background.paper', p: { xs: 2, sm: 3 } }}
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
        この学園の下にある学校。学生の所属・先生の担当校は学校ごとに持ちます。
      </Typography>

      {notice && (
        // ボタンを押した結果として後から出す通知なので、読み上げを割り込ませる（components/common/Alert の注意）
        <Alert severity="success" role="alert" onClose={() => setNotice(null)} sx={{ mb: 2 }}>
          <AlertTitle>{notice}</AlertTitle>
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
            description="学生の所属・先生の担当校は、学校を追加してから設定できます。"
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
          <Table size="small" sx={{ minWidth: 840 }}>
            <TableHead>
              <TableRow>
                <TableCell>学校名</TableCell>
                <TableCell>状態</TableCell>
                <TableCell>契約プラン</TableCell>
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
                  <TableCell>{contractLabel(s)}</TableCell>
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

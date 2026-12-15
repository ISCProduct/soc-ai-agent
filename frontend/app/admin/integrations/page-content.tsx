'use client'

import { useCallback, useEffect, useId, useRef, useState, type FormEvent } from 'react'
import {
  Alert,
  Box,
  Button,
  Checkbox,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  FormControlLabel,
  FormGroup,
  FormHelperText,
  FormLabel,
  MenuItem,
  Paper,
  Radio,
  RadioGroup,
  Stack,
  TextField,
  Typography,
} from '@mui/material'
import { AdminPageHeader } from '@/components/admin/AdminPageHeader'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { toAdminErrorMessage } from '@/lib/admin/fetch'
import { getAdminSchoolAccess, type AdminSchool } from '@/lib/admin/school-access'
import {
  INTEGRATION_KIND_LABELS,
  integrationScopeLabel,
  issueIntegrationClient,
  listIntegrationClients,
  revokeIntegrationClient,
  type IntegrationClient,
  type IntegrationClientKind,
  type IssuedIntegrationClient,
} from '@/lib/admin/integrations'

function formatDateTime(iso: string | null): string {
  if (!iso) return 'まだ使われていません'
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleString('ja-JP', { year: 'numeric', month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })
}

/** 状態は色だけでなく字形と文字で示す（§19） */
function StatusChip({ status }: { status: IntegrationClient['status'] }) {
  return status === 'active'
    ? <Chip size="small" color="success" label="● 有効" />
    : <Chip size="small" label="× 停止済み" />
}

type LoadState = 'loading' | 'ready' | 'failed'

/**
 * 外部連携（API）の認証情報（SOCAIAGENT-857）。
 *
 * 就職ポータルなどの外部システムが担当校のデータを送るための認証情報を、学校ごとに発行・停止する。
 * 秘密の値（client_secret / API キー）は発行直後の画面で一度だけ表示し、閉じたら再表示できない。
 * 担当校の判定は Backend が行う（担当校0件の職員は一覧が空で、発行できない）。
 */
export default function AdminIntegrationsPage() {
  const [state, setState] = useState<LoadState>('loading')
  const [error, setError] = useState('')
  const [clients, setClients] = useState<IntegrationClient[]>([])
  const [scopes, setScopes] = useState<string[]>([])
  const [schools, setSchools] = useState<AdminSchool[]>([])
  const [issueOpen, setIssueOpen] = useState(false)
  const [revokeTarget, setRevokeTarget] = useState<IntegrationClient | null>(null)
  const [actionError, setActionError] = useState('')

  const load = useCallback(async () => {
    setState('loading')
    setError('')
    try {
      const [list, access] = await Promise.all([listIntegrationClients(), getAdminSchoolAccess()])
      setClients(list.clients)
      setScopes(list.scopes)
      setSchools(access.schools)
      setState('ready')
    } catch (e) {
      setState('failed')
      setError(toAdminErrorMessage(e, { fallback: '外部連携の認証情報を読み込めませんでした' }))
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const schoolName = (id: number) => schools.find((s) => s.id === id)?.name ?? `学校 #${id}`
  const canIssue = state === 'ready' && schools.length > 0

  const revoke = async () => {
    if (!revokeTarget) return
    setActionError('')
    try {
      const updated = await revokeIntegrationClient(revokeTarget.id)
      setClients((prev) => prev.map((c) => (c.id === updated.id ? updated : c)))
      setRevokeTarget(null)
    } catch (e) {
      setRevokeTarget(null)
      setActionError(toAdminErrorMessage(e, { fallback: '認証情報を停止できませんでした' }))
    }
  }

  const issueButton = (
    <Button variant="contained" onClick={() => setIssueOpen(true)} disabled={!canIssue}>
      認証情報を発行する
    </Button>
  )

  return (
    <PageContainer maxWidth={ADMIN_PAGE_WIDTH.standard}>
      <AdminPageHeader
        title="外部連携（API）"
        description="就職ポータルなどの外部システムが、担当校のデータを送るための認証情報です。学校ごとに発行し、使わなくなったら停止します。"
        backHref="/admin"
        actions={issueButton}
      />

      {actionError && <Alert severity="error" sx={{ mb: 2 }} onClose={() => setActionError('')}>{actionError}</Alert>}
      {state === 'failed' && (
        <Alert severity="error" sx={{ mb: 2 }} action={<Button color="inherit" size="small" onClick={() => void load()}>再読み込み</Button>}>
          {error}
        </Alert>
      )}
      {state === 'loading' && <ListSkeleton rows={3} />}
      {state === 'ready' && schools.length === 0 && (
        <EmptyState
          title="担当校が割り当てられていません"
          description="外部連携の認証情報は担当校ごとに発行します。学校の管理者に担当校の割り当てを依頼してください。"
        />
      )}
      {state === 'ready' && schools.length > 0 && clients.length === 0 && (
        <EmptyState
          title="外部連携の認証情報はまだありません"
          description="外部システムから担当校へデータを送るときは、送り元ごとに認証情報を発行してください。"
          action={issueButton}
        />
      )}

      {state === 'ready' && clients.length > 0 && (
        <Stack component="ul" spacing={1.5} sx={{ listStyle: 'none', p: 0, m: 0 }}>
          {clients.map((c) => (
            <Paper component="li" key={c.id} variant="outlined" sx={{ p: 2 }}>
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5} sx={{ alignItems: { sm: 'flex-start' } }}>
                <Box sx={{ flex: 1, minWidth: 0 }}>
                  <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 0.5 }}>
                    <Typography component="h2" variant="subtitle1" fontWeight={700} sx={{ overflowWrap: 'anywhere' }}>{c.name}</Typography>
                    <StatusChip status={c.status} />
                  </Stack>
                  <Typography variant="body2" color="text.secondary">
                    {schoolName(c.school_id)} ・ {INTEGRATION_KIND_LABELS[c.kind] ?? c.kind}
                  </Typography>
                  <Typography variant="body2" sx={{ mt: 0.5 }}>
                    権限：{c.scopes.map(integrationScopeLabel).join('、')}
                  </Typography>
                  <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>
                    client_id：<Box component="code" sx={{ fontFamily: 'monospace' }}>{c.client_id}</Box>
                  </Typography>
                  <Typography variant="body2" color="text.secondary">
                    最終利用：{formatDateTime(c.last_used_at)}
                    {c.revoked_at && ` ・ 停止：${formatDateTime(c.revoked_at)}`}
                  </Typography>
                </Box>
                {c.status === 'active' && (
                  <Button color="error" variant="outlined" onClick={() => setRevokeTarget(c)} aria-label={`${c.name} の認証情報を停止する`}>
                    停止する
                  </Button>
                )}
              </Stack>
            </Paper>
          ))}
        </Stack>
      )}

      <IssueDialog
        open={issueOpen}
        schools={schools}
        scopes={scopes}
        onClose={() => setIssueOpen(false)}
        onIssued={(issued) => setClients((prev) => [issued.client, ...prev])}
      />

      <ConfirmDialog
        open={revokeTarget !== null}
        title="認証情報を停止しますか"
        message={`「${revokeTarget?.name ?? ''}」を停止すると、この認証情報を使う外部システムからの送信は直ちに受け付けなくなります。停止は取り消せません。再開するには新しく発行してください。`}
        confirmLabel="停止する"
        destructive
        onConfirm={revoke}
        onCancel={() => setRevokeTarget(null)}
      />
    </PageContainer>
  )
}

type IssueDialogProps = {
  open: boolean
  schools: AdminSchool[]
  scopes: string[]
  onClose: () => void
  onIssued: (issued: IssuedIntegrationClient) => void
}

/**
 * 発行ダイアログ。名前と権限を選んで発行し、秘密の値をこの場で一度だけ表示する。
 * 閉じると秘密の値は state から消え、再表示できない。
 */
function IssueDialog({ open, schools, scopes, onClose, onIssued }: IssueDialogProps) {
  const titleId = useId()
  const [schoolId, setSchoolId] = useState<number | ''>('')
  const [name, setName] = useState('')
  const [kind, setKind] = useState<IntegrationClientKind>('oauth')
  const [selected, setSelected] = useState<string[]>([])
  const [submitted, setSubmitted] = useState(false)
  const [busy, setBusy] = useState(false)
  // busy の state は描画まで反映されないため、続けて押したときの2回目を同期的に止める
  const submittingRef = useRef(false)
  const [error, setError] = useState('')
  const [issued, setIssued] = useState<IssuedIntegrationClient | null>(null)

  // 開くたびに入力と前回の秘密の値を捨てる
  useEffect(() => {
    if (!open) return
    setSchoolId(schools.length === 1 ? schools[0].id : '')
    setName('')
    setKind('oauth')
    setSelected([])
    setSubmitted(false)
    setError('')
    setIssued(null)
  }, [open, schools])

  const nameError = submitted && name.trim() === '' ? '名前を入力してください' : ''
  const schoolError = submitted && schoolId === '' ? '学校を選んでください' : ''
  const scopeError = submitted && selected.length === 0 ? '権限を1つ以上選んでください' : ''

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setSubmitted(true)
    if (name.trim() === '' || schoolId === '' || selected.length === 0 || submittingRef.current) return
    submittingRef.current = true
    setBusy(true)
    setError('')
    try {
      const result = await issueIntegrationClient({ school_id: schoolId, name: name.trim(), kind, scopes: selected })
      setIssued(result)
      onIssued(result)
    } catch (err) {
      setError(toAdminErrorMessage(err, { fallback: '認証情報を発行できませんでした' }))
    } finally {
      submittingRef.current = false
      setBusy(false)
    }
  }

  const close = () => {
    if (busy) return
    setIssued(null)
    onClose()
  }

  const toggleScope = (scope: string) =>
    setSelected((prev) => (prev.includes(scope) ? prev.filter((s) => s !== scope) : [...prev, scope]))

  if (issued) {
    return (
      <Dialog open={open} onClose={close} fullWidth maxWidth="sm" aria-labelledby={titleId}>
        <DialogTitle id={titleId}>認証情報を発行しました</DialogTitle>
        <DialogContent dividers>
          <Alert severity="warning" sx={{ mb: 2 }}>
            秘密の値はこの画面でだけ表示します。閉じると二度と表示できません。今すぐ控えて、外部システムの担当者へ安全な方法で渡してください。
          </Alert>
          <Stack spacing={2}>
            <SecretField label="client_id" value={issued.client.client_id} />
            {issued.client_secret && <SecretField label="client_secret" value={issued.client_secret} />}
            {issued.api_key && <SecretField label="API キー（X-API-Key ヘッダーで送る）" value={issued.api_key} />}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button variant="contained" onClick={close}>控えたので閉じる</Button>
        </DialogActions>
      </Dialog>
    )
  }

  return (
    <Dialog open={open} onClose={close} fullWidth maxWidth="sm" aria-labelledby={titleId}>
      <form onSubmit={(e) => void handleSubmit(e)} noValidate>
        <DialogTitle id={titleId}>認証情報を発行する</DialogTitle>
        <DialogContent dividers>
          <Stack spacing={2.5}>
            {error && <Alert severity="error">{error}</Alert>}
            {schools.length > 1 && (
              <TextField
                select
                required
                label="学校"
                value={schoolId}
                onChange={(e) => setSchoolId(e.target.value === '' ? '' : Number(e.target.value))}
                error={schoolError !== ''}
                helperText={schoolError || 'この学校のデータだけを送れる認証情報になります'}
              >
                {schools.map((s) => <MenuItem key={s.id} value={s.id}>{s.name}</MenuItem>)}
              </TextField>
            )}
            <TextField
              required
              label="名前"
              value={name}
              onChange={(e) => setName(e.target.value)}
              error={nameError !== ''}
              helperText={nameError || '送り元が分かる名前（例：○○就職ポータル）'}
              slotProps={{ htmlInput: { maxLength: 100 } }}
            />
            <FormControl>
              <FormLabel id={`${titleId}-kind`}>種類</FormLabel>
              <RadioGroup aria-labelledby={`${titleId}-kind`} value={kind} onChange={(e) => setKind(e.target.value === 'api_key' ? 'api_key' : 'oauth')}>
                <FormControlLabel value="oauth" control={<Radio />} label="OAuth（推奨）：client_id と client_secret で15分ごとにトークンを取得する" />
                <FormControlLabel value="api_key" control={<Radio />} label="API キー：OAuth を実装できない送り元向けの固定のキー" />
              </RadioGroup>
            </FormControl>
            <FormControl required error={scopeError !== ''} component="fieldset">
              <FormLabel component="legend">権限（必要なものだけ選ぶ）</FormLabel>
              <FormGroup>
                {scopes.map((scope) => (
                  <FormControlLabel
                    key={scope}
                    control={<Checkbox checked={selected.includes(scope)} onChange={() => toggleScope(scope)} />}
                    label={`${integrationScopeLabel(scope)}（${scope}）`}
                  />
                ))}
              </FormGroup>
              {scopeError && <FormHelperText>{scopeError}</FormHelperText>}
            </FormControl>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={close} disabled={busy}>キャンセル</Button>
          <Button type="submit" variant="contained" disabled={busy}>{busy ? '発行中…' : '発行する'}</Button>
        </DialogActions>
      </form>
    </Dialog>
  )
}

/** 秘密の値の表示。読み取り専用で、コピーボタンを添える。 */
function SecretField({ label, value }: { label: string; value: string }) {
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value)
      setCopied(true)
    } catch {
      setCopied(false)
    }
  }
  return (
    <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} sx={{ alignItems: { sm: 'center' } }}>
      <TextField
        label={label}
        value={value}
        fullWidth
        slotProps={{ htmlInput: { readOnly: true, style: { fontFamily: 'monospace' } } }}
      />
      <Button variant="outlined" onClick={() => void copy()} aria-label={`${label} をコピー`} sx={{ flexShrink: 0 }}>
        {copied ? 'コピーしました' : 'コピー'}
      </Button>
    </Stack>
  )
}

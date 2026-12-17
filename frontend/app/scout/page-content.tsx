'use client'

import { ErrorAlert } from '@/components/common/ErrorAlert'
import { ErrorState } from '@/components/common/ErrorState'
import Link from 'next/link'
import { formatDateTime } from '@/lib/i18n/format'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useRouter } from 'next/navigation'
import {
  Box,
  Button,
  Checkbox,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  IconButton,
  Paper,
  Stack,
  Typography,
} from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { ArrowBack } from '@mui/icons-material'
import { authService } from '@/lib/auth'
import { BottomNavSpacer } from '@/components/common/BottomNavSpacer'
import { EmptyState } from '@/components/common/EmptyState'
import { UserFacingApiError } from '@/lib/user-facing-error'
import ScoutLoading from './loading'
import {
  SCOUT_STATUS_LABEL,
  studentScoutService,
  type StudentScout,
} from '@/lib/scout/api'

const PAGE_SIZE = 30

function formatWhen(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '—'
  return formatDateTime(d)
}

function actionErrorMessage(error: unknown, fallback: string): string {
  return error instanceof UserFacingApiError ? error.message : fallback
}

export default function PageContent() {
  const router = useRouter()
  const [loading, setLoading] = useState(true)
  const [actionError, setActionError] = useState('')
  const [loadError, setLoadError] = useState('')
  const failedOffset = useRef(0)
  const [items, setItems] = useState<StudentScout[]>([])
  const [total, setTotal] = useState(0)
  const [offset, setOffset] = useState(0)
  const [blockedIds, setBlockedIds] = useState<number[]>([])
  const [opened, setOpened] = useState<StudentScout | null>(null)
  const [blockError, setBlockError] = useState('')
  const [blockTarget, setBlockTarget] = useState<StudentScout | null>(null)
  const [pendingId, setPendingId] = useState<number | null>(null)
  const [contactShareEnabled, setContactShareEnabled] = useState(false)
  const [acceptTarget, setAcceptTarget] = useState<StudentScout | null>(null)
  const [shareEmail, setShareEmail] = useState(false)
  const [notice, setNotice] = useState('')
  const loadSeq = useRef(0)
  const actionSeq = useRef<Record<number, number>>({})

  const load = useCallback(async (nextOffset: number, showLoading = false) => {
    const seq = ++loadSeq.current
    failedOffset.current = nextOffset
    setLoadError('')
    if (showLoading) setLoading(true)
    try {
      const data = await studentScoutService.list({ limit: PAGE_SIZE, offset: nextOffset })
      if (seq !== loadSeq.current) return
      setItems(data.items)
      setTotal(data.total)
      setBlockedIds(data.blocked_company_ids || [])
      setContactShareEnabled(data.contact_share_enabled === true)
      setOffset(nextOffset)
    } catch {
      if (seq !== loadSeq.current) return
      setLoadError('スカウトを取得できませんでした')
    } finally {
      if (seq === loadSeq.current) setLoading(false)
    }
  }, [])

  useEffect(() => {
    const user = authService.getStoredUser()
    if (!user || user.is_guest) {
      router.replace('/login')
      return
    }
    void load(0)
  }, [router, load])

  const beginAction = (id: number) => {
    const seq = (actionSeq.current[id] ?? 0) + 1
    actionSeq.current[id] = seq
    setActionError('')
    setPendingId(id)
    return seq
  }

  const isCurrentAction = (id: number, seq: number) => actionSeq.current[id] === seq

  const openScout = async (s: StudentScout) => {
    const seq = beginAction(s.id)
    try {
      const viewed = await studentScoutService.view(s.id)
      if (!isCurrentAction(s.id, seq)) return
      setItems((prev) =>
        prev.map((x) => (x.id === s.id ? { ...x, status: viewed.status } : x)),
      )
      setOpened({ ...s, status: viewed.status, message: viewed.message || s.message })
    } catch (error) {
      if (!isCurrentAction(s.id, seq)) return
      setActionError(actionErrorMessage(error, '内容を開けませんでした'))
    } finally {
      if (isCurrentAction(s.id, seq)) setPendingId((cur) => (cur === s.id ? null : cur))
    }
  }

  // shareEmail は開示同意の機能が有効なときだけ渡す（無効なら従来どおり本文なしで承諾）
  const accept = async (id: number, shareEmail?: boolean) => {
    const seq = beginAction(id)
    setNotice('')
    try {
      const res = await (shareEmail === undefined
        ? studentScoutService.accept(id)
        : studentScoutService.accept(id, shareEmail))
      if (!isCurrentAction(id, seq)) return
      setItems((prev) =>
        prev.map((x) =>
          x.id === id ? { ...x, status: res.status, contact_shared_at: res.contact_shared_at ?? null } : x,
        ),
      )
      if (shareEmail && !res.contact_shared_at) {
        setNotice('承諾しました。メールアドレスは開示されていません。')
      }
    } catch (error) {
      if (!isCurrentAction(id, seq)) return
      setActionError(actionErrorMessage(error, '承諾に失敗しました'))
    } finally {
      if (isCurrentAction(id, seq)) setPendingId((cur) => (cur === id ? null : cur))
    }
  }

  const openAccept = (s: StudentScout) => {
    if (!contactShareEnabled) {
      void accept(s.id)
      return
    }
    setShareEmail(false)
    setAcceptTarget(s)
  }

  const confirmAccept = () => {
    if (!acceptTarget) return
    const id = acceptTarget.id
    const share = shareEmail
    setAcceptTarget(null)
    void accept(id, share)
  }

  const decline = async (id: number) => {
    const seq = beginAction(id)
    try {
      const res = await studentScoutService.decline(id)
      if (!isCurrentAction(id, seq)) return
      setItems((prev) => prev.map((x) => (x.id === id ? { ...x, status: res.status } : x)))
    } catch (error) {
      if (!isCurrentAction(id, seq)) return
      setActionError(actionErrorMessage(error, '辞退に失敗しました'))
    } finally {
      if (isCurrentAction(id, seq)) setPendingId((cur) => (cur === id ? null : cur))
    }
  }

  const block = async (s: StudentScout) => {
    setBlockError('')
    try {
      await studentScoutService.blockCompany(s.company_id)
      setBlockedIds((prev) => (prev.includes(s.company_id) ? prev : [...prev, s.company_id]))
      setBlockTarget(null)
    } catch (error) {
      setBlockError(actionErrorMessage(error, 'ブロックに失敗しました'))
    }
  }

  if (loading) {
    // ルートの loading.tsx と同じ形にし、読み込みの表示が途中で切り替わらないようにする（SOCAIAGENT-810）
    return <ScoutLoading />
  }

  const hasPreviousPage = offset > 0
  const hasNextPage = offset + PAGE_SIZE < total

  return (
    <Box sx={{ maxWidth: 800, mx: 'auto', p: { xs: 2, sm: 3 } }}>
      <Stack direction="row" alignItems="center" spacing={1} mb={1}>
        <IconButton onClick={() => router.back()} aria-label="戻る">
          <ArrowBack />
        </IconButton>
        <Typography variant="h5" component="h1" fontWeight="bold">
          受け取ったスカウト
        </Typography>
      </Stack>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 2, pl: 6 }}>
        企業からのオファーを確認できます。承諾すると、その企業に氏名・学校・写真が見えるようになります。
      </Typography>

      <ErrorAlert error={actionError} onClose={() => setActionError('')} />
      {loadError && (
        <ErrorState title={loadError} onRetry={() => void load(failedOffset.current, total === 0)} />
      )}

      {notice && (
        <Alert severity="info" sx={{ mb: 2 }} onClose={() => setNotice('')}>
          {notice}
        </Alert>
      )}

      {blockedIds.length > 0 && (
        <Alert severity="info" sx={{ mb: 2 }}>
          ブロック中の企業があります（ID: {blockedIds.join('、')}）。新しいスカウトは届きません。
        </Alert>
      )}

      {items.length === 0 && total === 0 && !loadError ? (
        <Paper variant="outlined">
          <EmptyState
            title="届いているスカウトはまだありません"
            description="企業が送るとここに表示されます。公開設定はプロフィールから変更できます。"
            titleComponent="h2"
            action={
              <Button component={Link} href="/profile">
                公開設定を確認
              </Button>
            }
          />
        </Paper>
      ) : (
        <Stack spacing={1.5}>
          {items.map((s) => (
            <Paper key={s.id} variant="outlined" sx={{ p: 2 }}>
              <Stack
                direction="row"
                justifyContent="space-between"
                alignItems="flex-start"
                gap={1}
                flexWrap="wrap"
              >
                <Box>
                  <Typography fontWeight="bold">{s.company_name || `企業 #${s.company_id}`}</Typography>
                  <Typography variant="caption" color="text.secondary">
                    {formatWhen(s.created_at)}
                  </Typography>
                </Box>
                <Chip size="small" label={SCOUT_STATUS_LABEL[s.status]} />
              </Stack>
              {/* 企業に出るのは承諾のまま・機能有効・公開設定オン・ブロックなしのときだけ。
                  公開設定とブロックの今の状態はこの一覧では持たないので、「開示中」と断定せず条件付きで伝える */}
              {s.contact_shared_at && (
                <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>
                  {s.status === 'accepted' && contactShareEnabled
                    ? `この企業へのメールアドレスの開示に同意済み（${formatWhen(s.contact_shared_at)}）。公開設定がオンで、この企業をブロックしていない間だけ、企業の画面に表示されます`
                    : '過去にメールアドレスを開示した記録があります（現在はこの企業に表示されません）'}
                </Typography>
              )}
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} sx={{ mt: 1.5 }}>
                <Button variant="contained" size="small" disabled={pendingId === s.id} onClick={() => void openScout(s)}>
                  内容を確認
                </Button>
                {(s.status === 'sent' || s.status === 'viewed') && (
                  <Button size="small" disabled={pendingId === s.id} onClick={() => openAccept(s)}>
                    このスカウトを承諾
                  </Button>
                )}
                {s.status !== 'declined' && (
                  <Button size="small" disabled={pendingId === s.id} onClick={() => void decline(s.id)}>
                    このスカウトを辞退
                  </Button>
                )}
                <Button size="small" color="error" onClick={() => { setBlockError(''); setBlockTarget(s) }}>
                  この企業をブロック
                </Button>
              </Stack>
            </Paper>
          ))}
        </Stack>
      )}

      {total > PAGE_SIZE && (
        <Box sx={{ mt: 2, display: 'flex', gap: 1, alignItems: 'center' }}>
          <Button
            size="small"
            aria-disabled={!hasPreviousPage}
            tabIndex={hasPreviousPage ? undefined : -1}
            sx={{ '&[aria-disabled="true"]': { color: 'action.disabled' } }}
            onClick={() => { if (hasPreviousPage) void load(offset - PAGE_SIZE) }}
          >
            前へ
          </Button>
          <Typography variant="body2" color="text.secondary">
            {offset + 1}–{Math.min(offset + PAGE_SIZE, total)} / {total}件
          </Typography>
          <Button
            size="small"
            aria-disabled={!hasNextPage}
            tabIndex={hasNextPage ? undefined : -1}
            sx={{ '&[aria-disabled="true"]': { color: 'action.disabled' } }}
            onClick={() => { if (hasNextPage) void load(offset + PAGE_SIZE) }}
          >
            次へ
          </Button>
        </Box>
      )}

      <Dialog open={Boolean(opened)} onClose={() => setOpened(null)} fullWidth maxWidth="sm" aria-labelledby="scout-message-title">
        <DialogTitle id="scout-message-title">{opened?.company_name}からのスカウト</DialogTitle>
        <DialogContent>
          <Typography variant="body1" sx={{ whiteSpace: 'pre-wrap', pt: 1 }}>
            {opened?.message}
          </Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setOpened(null)}>閉じる</Button>
        </DialogActions>
      </Dialog>

      <Dialog
        open={Boolean(acceptTarget)}
        onClose={() => setAcceptTarget(null)}
        fullWidth
        maxWidth="sm"
        aria-labelledby="scout-accept-title"
      >
        <DialogTitle id="scout-accept-title">このスカウトを承諾しますか</DialogTitle>
        <DialogContent>
          <Typography variant="body2" sx={{ mb: 2 }}>
            承諾すると、{acceptTarget?.company_name}に氏名・学校・写真が見えるようになります。
          </Typography>
          <FormControlLabel
            control={<Checkbox checked={shareEmail} onChange={(e) => setShareEmail(e.target.checked)} />}
            label={`${acceptTarget?.company_name ?? 'この企業'}にメールアドレスを開示する（選考の連絡を受けるため）`}
          />
          <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>
            開示するのはこの企業だけです。開示した後は取り消せません（企業が控えた連絡先は消せません）。辞退・ブロック・公開設定をオフにすると、この企業の画面には表示されなくなります。チェックしなくても承諾はできます。
          </Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setAcceptTarget(null)}>キャンセル</Button>
          <Button variant="contained" onClick={confirmAccept}>
            承諾する
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog
        open={Boolean(blockTarget)}
        onClose={() => setBlockTarget(null)}
        aria-labelledby="scout-block-title"
        aria-describedby="scout-block-description"
      >
        <DialogTitle id="scout-block-title">この企業をブロックしますか</DialogTitle>
        <DialogContent>
          <ErrorAlert error={blockError} onClose={() => setBlockError('')} />
          <Typography id="scout-block-description">
            {blockTarget?.company_name}
            からの新しいスカウトは届かなくなります。すでに届いている文面は履歴に残ります。
            {blockTarget?.contact_shared_at && '開示したメールアドレスも、この企業の画面には表示されなくなります。'}
          </Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setBlockTarget(null)}>キャンセル</Button>
          <Button
            color="error"
            variant="contained"
            onClick={() => blockTarget && void block(blockTarget)}
          >
            ブロックする
          </Button>
        </DialogActions>
      </Dialog>

      <BottomNavSpacer />
    </Box>
  )
}

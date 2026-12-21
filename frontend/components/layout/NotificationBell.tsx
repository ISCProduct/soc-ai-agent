'use client'

import { ErrorAlert } from '@/components/common/ErrorAlert'
import { ErrorState } from '@/components/common/ErrorState'
import { useCallback, useEffect, useRef, useState, type MouseEvent } from 'react'
import { usePathname, useRouter } from 'next/navigation'
import {
  Badge,
  Box,
  Button,
  IconButton,
  List,
  ListItemButton,
  ListItemText,
  Popover,
  Stack,
  Tooltip,
  Typography,
  useMediaQuery,
  useTheme,
} from '@mui/material'
import { visuallyHidden } from '@mui/utils'
import NotificationsNoneIcon from '@mui/icons-material/NotificationsNone'
import CloseIcon from '@mui/icons-material/Close'
import { formatDateTime } from '@/lib/i18n/format'
import { getStudentHeaderKind } from '@/lib/sidebar-nav'
import { useInterviewSessionActive } from '@/app/interview/sessionChrome'
import { useHasStoredUser } from './useHasStoredUser'
import {
  NOTIFICATIONS_CHANGED_EVENT,
  NOTIFICATION_KIND_LABELS,
  emitNotificationsChanged,
  fetchNotifications,
  fetchUnreadCount,
  markAllNotificationsRead,
  markNotificationRead,
  safeNotificationLink,
  type AppNotification,
} from '@/lib/notifications'
import { ListSkeleton } from '@/components/common/ListSkeleton'

/** 未読の件数を見直す間隔。ページを開いたまま新しい通知に気づけるようにする。 */
const POLL_INTERVAL_MS = 60_000
/** 一覧で一度に読む件数。 */
const PAGE_SIZE = 20

function formatTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return formatDateTime(d, { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })
}

/**
 * ヘッダのベルと未読バッジ（#2033）。締切・選考結果・スカウト・先生の案内を見落とさないようにする。
 * 学生の画面（下のナビと同じ範囲）で、ログイン中だけ出す。AI 面接の本番中は操作の邪魔になるので隠す。
 */
export function NotificationBell({ placement = 'global' }: { placement?: 'global' | 'inline' }) {
  const pathname = usePathname()
  const theme = useTheme()
  const desktop = useMediaQuery(theme.breakpoints.up('md'))
  const interviewSessionActive = useInterviewSessionActive()
  const { mounted, storedUser } = useHasStoredUser()
  const inline = placement === 'inline'
  const header = getStudentHeaderKind(pathname)
  const expectedPlacement = header === 'mobile-page' && desktop ? 'global' : 'inline'

  if (header === 'hidden' || interviewSessionActive) return null
  if (placement !== expectedPlacement) return null
  if (!mounted) {
    return inline ? <Box aria-hidden="true" sx={{ width: 44, height: 44, flexShrink: 0 }} /> : null
  }
  if (!storedUser || storedUser.is_admin) return null

  // 別画面や別の幅に切り替わったときは、古いボタンに紐づく一覧を閉じる。
  return <NotificationBellContent key={`${pathname}:${desktop}:${storedUser.user_id}`} inline={inline} />
}

function NotificationBellContent({ inline }: { inline: boolean }) {
  const router = useRouter()
  const [unread, setUnread] = useState(0)
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const [items, setItems] = useState<AppNotification[]>([])
  const [loading, setLoading] = useState(false)
  const [loadError, setLoadError] = useState<{ message: string; more: boolean } | null>(null)
  const [actionError, setActionError] = useState('')
  const listRequest = useRef(0)
  const [hasMore, setHasMore] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)

  const refreshCount = useCallback(async () => {
    try {
      setUnread(await fetchUnreadCount())
    } catch {
      // バッジは補助の表示なので、取れなくても画面は止めない（次の見直しで取り直す）
    }
  }, [])

  useEffect(() => {
    void refreshCount()
    const timer = setInterval(() => {
      if (document.visibilityState === 'visible') void refreshCount()
    }, POLL_INTERVAL_MS)
    const onFocus = () => void refreshCount()
    window.addEventListener('focus', onFocus)
    return () => {
      clearInterval(timer)
      window.removeEventListener('focus', onFocus)
    }
  }, [refreshCount])

  const loadList = useCallback(async () => {
    const request = ++listRequest.current
    setLoading(true)
    setLoadingMore(false)
    setLoadError(null)
    try {
      const data = await fetchNotifications(PAGE_SIZE)
      if (request !== listRequest.current) return
      setItems(data.notifications)
      setHasMore(data.notifications.length === PAGE_SIZE)
      setUnread(data.unread_count)
    } catch {
      if (request === listRequest.current) setLoadError({ message: '通知を読み込めませんでした', more: false })
    } finally {
      if (request === listRequest.current) setLoading(false)
    }
  }, [])

  // 21件目より古い通知も確認できるようにする（新しい分だけ既読にしても、古い未読に届くように）
  const loadMore = async () => {
    const last = items[items.length - 1]
    if (!last || loading || loadingMore) return
    const request = ++listRequest.current
    setLoadingMore(true)
    setLoadError(null)
    try {
      const data = await fetchNotifications(PAGE_SIZE, last.id)
      if (request !== listRequest.current) return
      setItems((prev) => [...prev, ...data.notifications.filter((n) => !prev.some((p) => p.id === n.id))])
      setHasMore(data.notifications.length === PAGE_SIZE)
      setUnread(data.unread_count)
    } catch {
      if (request === listRequest.current) setLoadError({ message: '通知の続きを読み込めませんでした', more: true })
    } finally {
      if (request === listRequest.current) setLoadingMore(false)
    }
  }

  // ホームのお知らせで既読にしたら、バッジ（と開いている一覧）も取り直す
  useEffect(() => {
    const onChanged = () => {
      void refreshCount()
      if (anchor) void loadList()
    }
    window.addEventListener(NOTIFICATIONS_CHANGED_EVENT, onChanged)
    return () => window.removeEventListener(NOTIFICATIONS_CHANGED_EVENT, onChanged)
  }, [anchor, refreshCount, loadList])

  const open = (e: MouseEvent<HTMLElement>) => {
    setAnchor(e.currentTarget)
    void loadList()
  }

  const openItem = async (n: AppNotification) => {
    if (!n.read_at) {
      setItems((prev) => prev.map((x) => (x.id === n.id ? { ...x, read_at: new Date().toISOString() } : x)))
      setUnread((u) => Math.max(0, u - 1))
      markNotificationRead(n.id)
        .then(() => emitNotificationsChanged())
        .catch(() => {
          setActionError('既読にできませんでした。もう一度お試しください')
          emitNotificationsChanged()
        })
    }
    const link = safeNotificationLink(n.link)
    if (link) {
      setAnchor(null)
      router.push(link)
    }
  }

  const readAll = async () => {
    setActionError('')
    try {
      await markAllNotificationsRead()
      setItems((prev) => prev.map((x) => (x.read_at ? x : { ...x, read_at: new Date().toISOString() })))
      setUnread(0)
      emitNotificationsChanged()
    } catch {
      setActionError('既読にできませんでした。もう一度お試しください')
    }
  }

  return (
    <>
      <Tooltip title="通知">
        <IconButton
          onClick={open}
          aria-label={unread > 0 ? `通知（未読 ${unread} 件）` : '通知'}
          aria-haspopup="dialog"
          aria-expanded={Boolean(anchor)}
          sx={{
            position: inline ? 'relative' : 'fixed',
            // 印刷（ポートフォリオの PDF など）に載せない
            '@media print': { display: 'none' },
            top: inline ? undefined : 8,
            right: inline ? undefined : 8,
            zIndex: inline ? undefined : (theme) => theme.zIndex.appBar + 1,
            bgcolor: 'background.paper',
            width: 44,
            height: 44,
            flexShrink: 0,
            borderRadius: 1,
            border: '1px solid',
            borderColor: 'divider',
            color: 'text.secondary',
            '&:hover': { bgcolor: 'background.paper' },
          }}
        >
          <Badge badgeContent={unread} color="error" max={99}>
            <NotificationsNoneIcon />
          </Badge>
        </IconButton>
      </Tooltip>
      <Popover
        open={Boolean(anchor)}
        anchorEl={anchor}
        onClose={() => setAnchor(null)}
        anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
        transformOrigin={{ vertical: 'top', horizontal: 'right' }}
        slotProps={{
          paper: {
            role: 'dialog',
            'aria-label': '通知一覧',
            sx: { width: { xs: 'calc(100vw - 32px)', sm: 360 }, maxHeight: 'min(480px, calc(100dvh - 160px))', mt: 1, borderRadius: 1 },
          },
        }}
      >
        <Stack direction="row" sx={{ px: 2, py: 1.5, alignItems: 'center', justifyContent: 'space-between' }}>
          <Typography variant="subtitle1" component="h2" fontWeight={600}>通知</Typography>
          <Button size="small" onClick={() => void readAll()} disabled={unread === 0} sx={{ minHeight: 44, ml: 'auto' }}>すべて既読にする</Button>
          <IconButton aria-label="通知を閉じる" onClick={() => setAnchor(null)} sx={{ width: 44, height: 44, flexShrink: 0 }}>
            <CloseIcon />
          </IconButton>
        </Stack>
        <ErrorAlert error={actionError} onClose={() => setActionError('')} sx={{ mx: 2, mb: 1 }} />
        {loadError && (
          <Box sx={{ mx: 2 }}>
            <ErrorState title={loadError.message} onRetry={() => void (loadError.more ? loadMore() : loadList())} />
          </Box>
        )}
        {loading && items.length === 0 && (
          <Box sx={{ px: 2, pb: 2 }}><ListSkeleton rows={3} rowHeight={64} label="通知を読み込み中" /></Box>
        )}
        {!loading && !loadError && items.length === 0 && (
          <Typography color="text.secondary" sx={{ px: 2, pb: 2 }}>
            新しい通知はありません。選考の結果やスカウト、先生からの案内が届くとここに表示されます。
          </Typography>
        )}
        {items.length > 0 && (
          <List dense disablePadding sx={{ overflowY: 'auto' }}>
            {items.map((n) => (
              <ListItemButton
                key={n.id}
                onClick={() => void openItem(n)}
                sx={{ alignItems: 'flex-start', bgcolor: n.read_at ? undefined : 'action.hover' }}
              >
                <ListItemText
                  primary={
                    <Stack direction="row" spacing={1} sx={{ alignItems: 'baseline' }}>
                      <Typography variant="caption" color="primary">{NOTIFICATION_KIND_LABELS[n.kind] ?? 'お知らせ'}</Typography>
                      <Typography variant="body2" fontWeight={n.read_at ? 400 : 700}>
                        {n.read_at ? null : <Box component="span" sx={visuallyHidden}>未読 </Box>}
                        {n.title}
                      </Typography>
                    </Stack>
                  }
                  secondary={
                    <>
                      {n.body && <Typography component="span" variant="body2" display="block" color="text.secondary">{n.body}</Typography>}
                      <Typography component="span" variant="caption" color="text.secondary">{formatTime(n.created_at)}</Typography>
                    </>
                  }
                />
              </ListItemButton>
            ))}
          </List>
        )}
        {items.length > 0 && hasMore && (
          <Box sx={{ textAlign: 'center', py: 1 }}>
            <Button size="small" onClick={() => void loadMore()} disabled={loading || loadingMore}>
              {loadingMore ? '読み込み中…' : 'さらに読み込む'}
            </Button>
          </Box>
        )}
      </Popover>
    </>
  )
}

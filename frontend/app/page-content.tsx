'use client'

import { ErrorState } from '@/components/common/ErrorState'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { useState, useEffect, useCallback, useRef } from 'react'
import { useRouter } from 'next/navigation'
import { Box, Button, IconButton, AppBar, Toolbar, Typography, Link as MuiLink, useMediaQuery, useTheme } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import NextLink from 'next/link'
import { Menu as MenuIcon } from '@mui/icons-material'
import { useStudentMobileMenu } from '@/components/layout/StudentSidebarLayout'
import { ConsultHome } from '@/components/home/ConsultHome'
import { HomeRightPanel } from '@/components/home/HomeRightPanel'
import { MuiChat } from '@/components/mui-chat'
import { PageLoading } from '@/components/common/PageLoading'
import { authService, User } from '@/lib/auth'
import { WhatsNewEntry, fetchWhatsNewEntries, hasUnreadWhatsNew, markWhatsNewAsSeen } from '@/lib/whats-new-data'
import { fetchResumeStatus, resumeReminderMessage } from '@/lib/resume-reminder'
import {
  canDismiss,
  dismissGuidance,
  fetchActiveGuidances,
  withDismissing,
  withoutDismissing,
  type StudentGuidance,
} from '@/lib/teacher-guidance'
import { NextActionsBar } from '@/components/home/NextActionsBar'
import { NoticeStack, type Notice } from '@/components/home/NoticeStack'
import {
  NOTIFICATIONS_CHANGED_EVENT,
  emitNotificationsChanged,
  fetchUnreadNotifications,
  markNotificationRead,
  safeNotificationLink,
  type AppNotification,
} from '@/lib/notifications'
import { AIBudgetNotice } from '@/components/home/AIBudgetNotice'
import styles from './page.module.css'

export default function PageContent() {
  const router = useRouter()
  const theme = useTheme()
  // 3カラム（右パネルあり）にする幅。狭い画面は従来どおり上に積む
  const showRightPanel = useMediaQuery(theme.breakpoints.up('lg'))
  const [user, setUser] = useState<User | null>(null)
  const [loading, setLoading] = useState(true)
  const { menuOpen, openMenu } = useStudentMobileMenu()
  const [whatsNewEntries, setWhatsNewEntries] = useState<WhatsNewEntry[]>([])
  const [showWhatsNewBanner, setShowWhatsNewBanner] = useState(false)
  const [resumeReminder, setResumeReminder] = useState<string | null>(null)
  const [guidances, setGuidances] = useState<StudentGuidance[]>([])
  const [guidanceError, setGuidanceError] = useState('')
  const [guidanceLoading, setGuidanceLoading] = useState(true)
  const guidanceRequest = useRef(0)
  const [guidanceLoadFailed, setGuidanceLoadFailed] = useState(false)
  // 閉じる処理中のID。連打すると同じ案内へ何度もPOSTが飛ぶ(教員側は disabled で防いでいる)
  const [dismissingIds, setDismissingIds] = useState<Set<number>>(() => new Set())
  // 未読のアプリ内通知（#2033）。先生の案内は上の案内として出しているので除く
  const [appNotices, setAppNotices] = useState<AppNotification[]>([])
  const noticesRequest = useRef(0)
  const [appNoticesLoadFailed, setAppNoticesLoadFailed] = useState(false)
  const [appNoticeError, setAppNoticeError] = useState('')

  // 未読の通知を取る。取得に失敗したら「通知なし」とは見せず、再読み込みできるようにする（先生の案内と同じ扱い）
  const loadAppNotices = useCallback(() => {
    const request = ++noticesRequest.current
    setAppNoticesLoadFailed(false)
    fetchUnreadNotifications(10, ['guidance'])
      .then((rows) => { if (request === noticesRequest.current) setAppNotices(rows) })
      .catch(() => { if (request === noticesRequest.current) setAppNoticesLoadFailed(true) })
  }, [])

  // ヘッダのベルで既読にしたら、ホームのお知らせも取り直す
  useEffect(() => {
    const onChanged = () => loadAppNotices()
    window.addEventListener(NOTIFICATIONS_CHANGED_EVENT, onChanged)
    return () => window.removeEventListener(NOTIFICATIONS_CHANGED_EVENT, onChanged)
  }, [loadAppNotices])

  // 教員案内の取得失敗はホームを壊さないが、「案内なし」とは見せない（#1691）。
  // 失敗を黙ると、教員が送った指導が届いていないことに学生が気づけない。
  const loadGuidances = useCallback(() => {
    const request = ++guidanceRequest.current
    setGuidanceLoading(true)
    setGuidanceLoadFailed(false)
    fetchActiveGuidances()
      .then((rows) => { if (request === guidanceRequest.current) setGuidances(rows) })
      .catch(() => { if (request === guidanceRequest.current) setGuidanceLoadFailed(true) })
      .finally(() => { if (request === guidanceRequest.current) setGuidanceLoading(false) })
  }, [])

  useEffect(() => {
    const storedUser = authService.getStoredUser()
    if (!storedUser) {
      router.replace('/login')
      return
    }
    // 職員（教員・キャリア担当）にはチャットを見せず、教員指導画面(/admin)へ送る。
    // 直リンクで / に来た場合もここで退避する。
    if (storedUser.is_staff) {
      router.replace('/admin')
      return
    }
    setUser(storedUser)
    setLoading(false)
    fetchWhatsNewEntries()
      .then((entries) => {
        setWhatsNewEntries(entries)
        setShowWhatsNewBanner(hasUnreadWhatsNew(entries))
      })
      .catch(() => {
        // 更新情報の取得失敗はチャット画面の利用を妨げない
      })
    fetchResumeStatus()
      .then((status) => setResumeReminder(resumeReminderMessage(status)))
      .catch(() => {
        // 履歴書状態の取得失敗はホーム画面を壊さない（バナーを出さない）
      })
    loadGuidances()
    loadAppNotices()
  }, [router, loadGuidances, loadAppNotices])

  // 既読にできなかったら、消した通知を戻して知らせる（成功したように見せない）
  const dismissAppNotice = (id: number) => {
    const target = appNotices.find((n) => n.id === id)
    setAppNotices((prev) => prev.filter((n) => n.id !== id))
    setAppNoticeError('')
    markNotificationRead(id)
      .then(() => emitNotificationsChanged())
      .catch(() => {
        if (target) setAppNotices((prev) => (prev.some((n) => n.id === id) ? prev : [target, ...prev]))
        setAppNoticeError('お知らせを既読にできませんでした。通信状況を確認して、もう一度お試しください')
      })
  }

  // 先生の案内を既読にする（右パネルの「読みました」と、狭い画面の Alert の × で共通）
  const dismissGuidanceById = (id: number) => {
    setGuidanceError('')
    setDismissingIds((prev) => withDismissing(prev, id))
    dismissGuidance(id)
      .then(() => setGuidances((prev) => prev.filter((x) => x.id !== id)))
      .catch(() => setGuidanceError('案内を閉じられませんでした。時間をおいて再度お試しください'))
      .finally(() => setDismissingIds((prev) => withoutDismissing(prev, id)))
  }

  const dismissWhatsNewBanner = () => {
    markWhatsNewAsSeen(whatsNewEntries)
    setShowWhatsNewBanner(false)
  }

  if (loading || !user) {
    return <PageLoading message="チャット画面を準備しています..." />
  }

  // お知らせは重要度順に並べ、既定では先頭1件だけ出す（#1576）。
  // 種類ごとに積むと、4種が同時に出たときチャット入力欄が画面外へ押し出される。
  // 先生の案内と、それ以外。広い画面では先生の案内を右パネルに、狭い画面では従来どおり上にまとめて積む。
  const guidanceNotices: Notice[] = []
  const otherNotices: Notice[] = []
  if (guidanceLoadFailed) {
    guidanceNotices.push({
      key: 'guidance-load-failed',
      node: (
        <ErrorState
          title="先生からの案内を読み込めませんでした"
          description="通信状況を確認して再読み込みしてください"
          onRetry={loadGuidances}
        />
      ),
    })
  }
  if (guidanceError) {
    guidanceNotices.push({
      key: 'guidance-error',
      node: (
        <ErrorAlert error={guidanceError} sx={{ borderRadius: 0 }} onClose={() => setGuidanceError('')} />
      ),
    })
  }
  for (const g of guidances) {
    guidanceNotices.push({
      key: `guidance-${g.id}`,
      node: (
        <Alert
          severity="info"
          // 閉じる処理中は無効化する。連打すると同じ案内へ何度もPOSTが飛ぶ。
          closeText="閉じる"
          onClose={!canDismiss(dismissingIds, g.id) ? undefined : () => dismissGuidanceById(g.id)}
          sx={{ borderRadius: 0 }}
        >
          <Box component="span" sx={{ fontWeight: 700 }}>先生から: </Box>
          {g.message}
          {g.suggested_industries && g.suggested_industries.length > 0 && (
            <>（参考: {g.suggested_industries.join('、')}）</>
          )}
          {/* 案内に返信・相談できる（#2028） */}
          <Box component="span" sx={{ display: 'block', mt: 0.5 }}>
            <MuiLink component={NextLink} href={`/consultations?thread=${g.id}`} sx={{ fontWeight: 600 }}>
              先生に返信する
            </MuiLink>
          </Box>
        </Alert>
      ),
    })
  }
  if (resumeReminder) {
    otherNotices.push({
      key: 'resume',
      node: (
        // MUI の Alert は action を渡すと onClose の閉じるボタンを描画しないため
        // (Alert.js: `action == null && onClose`)、導線は本文中に置いて閉じるボタンを残す。
        <Alert severity="warning" onClose={() => setResumeReminder(null)} sx={{ borderRadius: 0 }}>
          {resumeReminder}{' '}
          <MuiLink
            component={NextLink}
            href="/resume"
            sx={{ fontSize: '0.8rem', fontWeight: 600, color: 'inherit' }}
          >
            履歴書を確認する
          </MuiLink>
        </Alert>
      ),
    })
  }
  if (appNoticesLoadFailed) {
    otherNotices.push({
      key: 'notifications-load-failed',
      node: (
        <ErrorState
          title="お知らせ（選考・スカウト・予定）を読み込めませんでした"
          description="通信状況を確認して再読み込みしてください"
          onRetry={loadAppNotices}
        />
      ),
    })
  }
  if (appNoticeError) {
    otherNotices.push({
      key: 'notifications-error',
      node: (
        <ErrorAlert error={appNoticeError} sx={{ borderRadius: 0 }} onClose={() => setAppNoticeError('')} />
      ),
    })
  }
  for (const n of appNotices) {
    const link = safeNotificationLink(n.link)
    otherNotices.push({
      key: `notification-${n.id}`,
      node: (
        <Alert
          severity={n.kind === 'deadline' ? 'warning' : 'info'}
          onClose={() => dismissAppNotice(n.id)}
          sx={{ borderRadius: 0 }}
          action={
            link ? (
              <Button color="inherit" size="small" component={NextLink} href={link} onClick={() => dismissAppNotice(n.id)}>
                確認する
              </Button>
            ) : undefined
          }
        >
          {n.title}
        </Alert>
      ),
    })
  }
  if (showWhatsNewBanner && whatsNewEntries.length > 0) {
    otherNotices.push({
      key: 'whats-new',
      node: (
        <Alert
          severity="info"
          onClose={dismissWhatsNewBanner}
          sx={{ borderRadius: 0 }}
          action={
            <Box
              component="a"
              href="/whats-new"
              sx={{ fontSize: '0.8rem', fontWeight: 600, color: 'inherit', textDecoration: 'underline', mr: 1, alignSelf: 'center' }}
            >
              詳しく見る
            </Box>
          }
        >
          新着情報: {whatsNewEntries[0].title}
        </Alert>
      ),
    })
  }

  const notices: Notice[] = [...guidanceNotices, ...otherNotices]

  return (
    <Box sx={{ display: 'flex', height: '100dvh', maxHeight: '100dvh', overflow: 'hidden' }}>
      <main className={styles.mainContent}>
        {/* モバイル用ヘッダー（ハンバーガーメニュー） */}
        <AppBar
          position="static"
          elevation={0}
          // 表示条件は sx に一本化する。
          // CSS Modules の `@media (min-width:900px){ display:none }` は
          // MUI が AppBar へ当てる `display:flex` に負けており、PCでも
          // 高さ49pxのモバイルヘッダーが残ってチャット内のタイトルと重複していた。
          sx={{
            display: { xs: 'flex', md: 'none' },
            backgroundColor: '#fff',
            borderBottom: '1px solid #e0e0e0',
          }}
        >
          <Toolbar variant="dense" sx={{ minHeight: 48 }}>
            <IconButton
              edge="start"
              onClick={openMenu}
              sx={{ mr: 1, color: 'text.primary' }}
              aria-label="メニューを開く"
              aria-expanded={menuOpen}
            >
              <MenuIcon />
            </IconButton>
            {/* モバイル専用の見出し（#1479）。PCでは AppBar ごと非表示になり、
                代わりに ChatHeader 側のタイトルが h1 として見える。 */}
            <Typography variant="subtitle1" component="h1" sx={{ fontWeight: 600, color: 'text.primary' }}>
              IT業界キャリアエージェント
            </Typography>
          </Toolbar>
        </AppBar>
        {/* 狭い画面（lg 未満）は右パネルが無いので、従来どおり上に積む */}
        {!showRightPanel && (
          <>
            <NextActionsBar />
            <AIBudgetNotice />
            <NoticeStack notices={notices} />
          </>
        )}
        <div className={styles.chatWrapper}>
          <MuiChat
            initialView={(ctx) => (
              <ConsultHome displayName={user.name} onSend={ctx.onSend} disabled={ctx.isLoading} progress={ctx.progress} />
            )}
          />
        </div>
      </main>
      {showRightPanel && (
        <HomeRightPanel
          guidances={guidances}
          guidanceLoadFailed={guidanceLoadFailed}
          guidanceLoading={guidanceLoading}
          guidanceError={guidanceError}
          onCloseGuidanceError={() => setGuidanceError('')}
          dismissingIds={dismissingIds}
          onDismissGuidance={dismissGuidanceById}
          onRetryGuidances={loadGuidances}
          notices={otherNotices}
        />
      )}
    </Box>
  )
}

'use client'

import { useState } from 'react'
import Link from 'next/link'
import { usePathname } from 'next/navigation'
import {
  Box,
  Drawer,
  List,
  ListItem,
  ListItemButton,
  ListItemIcon,
  ListItemText,
  Stack,
} from '@mui/material'
import BorderAllIcon from '@mui/icons-material/BorderAll'
import HistoryIcon from '@mui/icons-material/History'
import DescriptionIcon from '@mui/icons-material/Description'
import RecordVoiceOverIcon from '@mui/icons-material/RecordVoiceOver'
import AssessmentIcon from '@mui/icons-material/Assessment'
import EditNoteIcon from '@mui/icons-material/EditNote'
import CalendarMonthIcon from '@mui/icons-material/CalendarMonth'
import AssignmentIcon from '@mui/icons-material/Assignment'
import FavoriteIcon from '@mui/icons-material/Favorite'
import MailOutlineIcon from '@mui/icons-material/MailOutline'
import ManageAccountsIcon from '@mui/icons-material/ManageAccounts'
import HomeIcon from '@mui/icons-material/Home'
import FactCheckIcon from '@mui/icons-material/FactCheck'
import QuizIcon from '@mui/icons-material/Quiz'
import SchoolIcon from '@mui/icons-material/School'
import SearchIcon from '@mui/icons-material/Search'
import {
  GLOBAL_NAV_HOME_ITEMS,
  SIDEBAR_NAV_ITEMS,
  isCurrentNavExclusive,
  shouldShowStudentBottomNav,
} from '@/lib/sidebar-nav'
import { getResultsPathOrChat } from '@/lib/results-navigation'
import { useInterviewSessionActive } from '@/app/interview/sessionChrome'
import { useTranslations } from '@/lib/i18n'
import { useHasStoredUser } from './useHasStoredUser'
import { StudentMenuButton } from './StudentMenuButton'

type NavHref = (typeof SIDEBAR_NAV_ITEMS)[number]['href'] | (typeof GLOBAL_NAV_HOME_ITEMS)[number]['href']

const NAV_ICONS: Record<NavHref, React.ReactNode> = {
  '/': <HomeIcon color="primary" />,
  '/results': <FactCheckIcon color="primary" />,
  '/correlation-diagram': <BorderAllIcon color="primary" />,
  '/chat-history': <HistoryIcon color="primary" />,
  '/resume': <DescriptionIcon color="primary" />,
  '/assessments': <QuizIcon color="primary" />,
  '/ability-assessments': <QuizIcon color="primary" />,
  '/interview': <RecordVoiceOverIcon color="primary" />,
  '/interview/history': <AssessmentIcon color="primary" />,
  '/es-rewrite': <EditNoteIcon color="primary" />,
  '/schedule': <CalendarMonthIcon color="primary" />,
  '/favorites': <FavoriteIcon color="primary" />,
  '/applications': <AssignmentIcon color="primary" />,
  '/graduate-outcomes': <SchoolIcon color="primary" />,
  '/companies': <SearchIcon color="primary" />,
  '/scout': <MailOutlineIcon color="primary" />,
  '/profile': <ManageAccountsIcon color="primary" />,
}

/**
 * ホーム画面以外のページから主要機能（ES・スケジュール・選考管理・相関図・面接履歴など）へ
 * 到達するための共通メニュー。ホームは HomeSidebar が同等の導線を持つため表示しない。
 * チャット進捗などホーム固有の責務は持たせず、ナビ項目のみを共通化する。
 */
export function GlobalNavMenu({
  placement = 'header',
  correlationSelection = false,
  notificationBell,
}: { placement?: 'header' | 'inline'; correlationSelection?: boolean; notificationBell?: React.ReactNode } = {}) {
  const pathname = usePathname() || ''
  const [open, setOpen] = useState(false)
  // 面接本番では、画面を広く使えるよう学生ナビを隠す（#1569）。
  const interviewSessionActive = useInterviewSessionActive()
  const t = useTranslations('nav')
  // 未ログインの訪問者には出さない（下部ナビと同じ判定。#2222）。中の項目はどれも認証が要る画面
  const { mounted, hasStoredUser } = useHasStoredUser()

  if (pathname === '/correlation-diagram' && !correlationSelection) return null
  if (pathname === '/' || !shouldShowStudentBottomNav(pathname)) return null
  if ((pathname === '/schedule') !== (placement === 'inline')) return null
  if (interviewSessionActive) return null
  if (!mounted || !hasStoredUser) return null

  const trigger = <StudentMenuButton open={open} onClick={() => setOpen(true)} />

  return (
    <>
      {placement === 'inline' ? trigger : (
        <Stack
          component="nav"
          aria-label={t('menu.header')}
          data-student-nav-header
          direction="row"
          spacing={1}
          alignItems="center"
          justifyContent="flex-end"
          sx={{ height: 'var(--student-nav-header-height, 56px)', px: { xs: 2, sm: 3 }, bgcolor: 'background.paper' }}
        >
          {trigger}
          {notificationBell}
        </Stack>
      )}
      <Drawer anchor="right" open={open} onClose={() => setOpen(false)}>
        <Box sx={{ width: 280 }} role="presentation">
          <List component="nav" aria-label={t('menu.label')}>
            {[...GLOBAL_NAV_HOME_ITEMS, ...SIDEBAR_NAV_ITEMS].map((item) => {
              // /interview と /interview/history のように前方一致が重なるときは、より長い方だけを現在地にする
              const current = isCurrentNavExclusive(pathname, item.href, SIDEBAR_NAV_ITEMS.map((o) => o.href))
              return (
                <ListItem key={item.href} disablePadding>
                  <ListItemButton
                    component={Link}
                    // 結果画面は自己分析のセッションが要る。無ければチャットへ送る。
                    href={item.href === '/results' ? getResultsPathOrChat() : item.href}
                    prefetch
                    selected={current}
                    aria-current={current ? 'page' : undefined}
                    onClick={() => setOpen(false)}
                  >
                    <ListItemIcon sx={{ minWidth: 36 }}>{NAV_ICONS[item.href]}</ListItemIcon>
                    <ListItemText
                      primary={item.label}
                      secondary={current ? t('menu.current') : undefined}
                      primaryTypographyProps={{ fontWeight: current ? 700 : 400 }}
                    />
                  </ListItemButton>
                </ListItem>
              )
            })}
          </List>
        </Box>
      </Drawer>
    </>
  )
}

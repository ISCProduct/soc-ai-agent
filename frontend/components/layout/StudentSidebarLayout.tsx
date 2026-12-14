'use client'

import { useEffect, useState, type ReactNode } from 'react'
import { usePathname, useRouter } from 'next/navigation'
import { Box, IconButton, Tooltip, useMediaQuery, useTheme } from '@mui/material'
import MenuIcon from '@mui/icons-material/Menu'
import { useInterviewSessionActive } from '@/app/interview/sessionChrome'
import { HomeSidebar } from '@/components/home/HomeSidebar'
import { authService } from '@/lib/auth'
import { HOME_LAYOUT } from '@/lib/home-theme'
import { useTranslations } from '@/lib/i18n'
import { shouldShowStudentBottomNav } from '@/lib/sidebar-nav'
import { NotificationBell } from './NotificationBell'
import { StudentHomeLink } from './StudentHomeLink'
import { useHasStoredUser } from './useHasStoredUser'

const MOBILE_HEADER_HEIGHT = '56px'

export function StudentSidebarLayout({ children }: { children: ReactNode }) {
  const pathname = usePathname() ?? ''
  const t = useTranslations('nav')
  const router = useRouter()
  const desktop = useMediaQuery(useTheme().breakpoints.up('md'))
  const { storedUser } = useHasStoredUser()
  const interviewSessionActive = useInterviewSessionActive()
  const [mobileMenuPath, setMobileMenuPath] = useState<string | null>(null)
  const [logoutPending, setLogoutPending] = useState(false)
  const sidebarUser = shouldShowStudentBottomNav(pathname) && !interviewSessionActive ? storedUser : null
  const menuOpen = sidebarUser !== null && !desktop && mobileMenuPath === pathname

  useEffect(() => {
    setMobileMenuPath(null)
  }, [pathname, desktop, sidebarUser?.user_id])

  async function logout() {
    setLogoutPending(true)
    await authService.logout()
    setMobileMenuPath(null)
    router.push('/login')
    setLogoutPending(false)
  }

  return (
    <>
      {sidebarUser && (
        <HomeSidebar
          key={sidebarUser.user_id}
          user={sidebarUser}
          onLogout={logout}
          logoutPending={logoutPending}
          mobileOpen={menuOpen}
          onMobileClose={() => setMobileMenuPath(null)}
        />
      )}
      {/* 本文は常に同じ場所に置き、サイドバーの表示切り替えで再マウントしない。 */}
      <Box
        sx={sidebarUser ? {
          '--student-content-height': { xs: `calc(100dvh - ${MOBILE_HEADER_HEIGHT})`, md: '100dvh' },
          paddingInlineStart: { md: `${HOME_LAYOUT.sidebarWidth}px` },
          '@media print': { paddingInlineStart: 0, '--student-content-height': 'auto' },
        } : undefined}
      >
        {sidebarUser && !desktop && (
          <Box
            component="header"
            sx={{
              position: 'sticky',
              top: 0,
              zIndex: (theme) => theme.zIndex.appBar,
              display: { xs: 'flex', md: 'none' },
              alignItems: 'center',
              gap: 1,
              height: MOBILE_HEADER_HEIGHT,
              px: 1.5,
              bgcolor: 'background.paper',
              borderBottom: 1,
              borderColor: 'divider',
              '@media print': { display: 'none' },
            }}
          >
            <Tooltip title={t('menu.open')}>
              <IconButton
                aria-label={t('menu.open')}
                aria-expanded={menuOpen}
                onClick={() => setMobileMenuPath(pathname)}
                sx={{ width: 44, height: 44, flexShrink: 0, color: 'text.primary' }}
              >
                <MenuIcon />
              </IconButton>
            </Tooltip>
            <Box component={pathname === '/' ? 'h1' : 'div'} sx={{ display: 'flex', flex: 1, minWidth: 0, m: 0 }}>
              <StudentHomeLink />
            </Box>
            <NotificationBell placement="inline" />
          </Box>
        )}
        {children}
      </Box>
    </>
  )
}

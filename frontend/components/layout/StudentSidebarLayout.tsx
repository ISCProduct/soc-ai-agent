'use client'

import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import { usePathname, useRouter } from 'next/navigation'
import { Box, useMediaQuery, useTheme } from '@mui/material'
import { useInterviewSessionActive } from '@/app/interview/sessionChrome'
import { HomeSidebar } from '@/components/home/HomeSidebar'
import { authService } from '@/lib/auth'
import { HOME_LAYOUT } from '@/lib/home-theme'
import { shouldShowStudentBottomNav, STUDENT_NAV_HEADER_HEIGHT } from '@/lib/sidebar-nav'
import { useHasStoredUser } from './useHasStoredUser'

const StudentMobileMenuContext = createContext<{
  menuAvailable: boolean
  menuOpen: boolean
  openMenu: () => void
} | null>(null)

export function useStudentMobileMenu() {
  return useContext(StudentMobileMenuContext)
}

export function StudentSidebarLayout({ children }: { children: ReactNode }) {
  const pathname = usePathname() ?? ''
  const router = useRouter()
  const desktop = useMediaQuery(useTheme().breakpoints.up('md'))
  const { storedUser } = useHasStoredUser()
  const interviewSessionActive = useInterviewSessionActive()
  const [mobileMenuPath, setMobileMenuPath] = useState<string | null>(null)
  const [logoutPending, setLogoutPending] = useState(false)
  const sidebarUser = shouldShowStudentBottomNav(pathname) && !interviewSessionActive ? storedUser : null
  const menuAvailable = sidebarUser !== null
  const menuOpen = menuAvailable && !desktop && mobileMenuPath === pathname

  useEffect(() => {
    setMobileMenuPath(null)
  }, [pathname, desktop])

  async function logout() {
    setLogoutPending(true)
    await authService.logout()
    setMobileMenuPath(null)
    router.push('/login')
    setLogoutPending(false)
  }

  return (
    <StudentMobileMenuContext.Provider value={{ menuAvailable, menuOpen, openMenu: () => setMobileMenuPath(pathname) }}>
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
      <Box sx={{
        paddingInlineStart: sidebarUser ? { md: `${HOME_LAYOUT.sidebarWidth}px` } : undefined,
        '&:has(> [data-student-nav-header])': {
          '--student-content-height': `calc(100dvh - ${STUDENT_NAV_HEADER_HEIGHT}px)`,
          '@media print': { '--student-content-height': '100dvh' },
        },
        '@media print': { paddingInlineStart: 0 },
      }}>
        {children}
      </Box>
    </StudentMobileMenuContext.Provider>
  )
}

'use client'

import { usePathname } from 'next/navigation'
import { Box, Stack } from '@mui/material'
import { useInterviewSessionActive } from '@/app/interview/sessionChrome'
import { getStudentHeaderKind, isPublicStudentPage, STUDENT_NAV_HEADER_HEIGHT } from '@/lib/sidebar-nav'
import { NotificationBell } from './NotificationBell'
import { StudentMenuButton } from './StudentMenuButton'
import { useStudentMobileMenu } from './StudentSidebarLayout'
import { useHasStoredUser } from './useHasStoredUser'

export function StudentHeaderActions() {
  const menu = useStudentMobileMenu()
  if (!menu) return null
  const { menuAvailable, menuOpen, openMenu } = menu

  return (
    <>
      {menuAvailable && (
        <Box sx={{ display: { xs: 'flex', md: 'none' }, '@media print': { display: 'none' } }}>
          <StudentMenuButton open={menuOpen} onClick={openMenu} />
        </Box>
      )}
      <NotificationBell placement="inline" />
    </>
  )
}

export function GlobalNavMenu() {
  const pathname = usePathname()
  const interviewSessionActive = useInterviewSessionActive()
  const { mounted, hasStoredUser } = useHasStoredUser()

  if (getStudentHeaderKind(pathname) !== 'shared' || interviewSessionActive) return null
  if (mounted ? !hasStoredUser : isPublicStudentPage(pathname)) return null

  return (
    <Stack
      data-student-nav-header
      direction="row"
      spacing={1}
      alignItems="center"
      justifyContent="flex-end"
      sx={{
        height: STUDENT_NAV_HEADER_HEIGHT,
        px: { xs: 2, sm: 3 },
        bgcolor: 'background.paper',
        '@media print': { display: 'none' },
      }}
    >
      <StudentHeaderActions />
    </Stack>
  )
}

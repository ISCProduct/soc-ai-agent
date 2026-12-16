import { Suspense } from 'react'
import { Box, CircularProgress } from '@mui/material'
import { PageContainer } from '@/components/admin/PageContainer'
import { StudentSearchContent } from '@/components/company-portal/StudentSearchContent'

function StudentsFallback() {
  return (
    <PageContainer maxWidth={1080}>
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }} role="status" aria-label="読み込み中">
        <CircularProgress />
      </Box>
    </PageContainer>
  )
}

export default function CompanyPortalStudentsPage() {
  return (
    <Suspense fallback={<StudentsFallback />}>
      <StudentSearchContent />
    </Suspense>
  )
}

import { Suspense } from 'react'
import { PageContainer } from '@/components/admin/PageContainer'
import { StudentSearchContent } from '@/components/company-portal/StudentSearchContent'
import { ListSkeleton } from '@/components/common/ListSkeleton'

function StudentsFallback() {
  return (
    <PageContainer maxWidth={1080}>
      <ListSkeleton rows={3} rowHeight={160} label="学生一覧を読み込み中" />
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

'use client'

import { useEffect } from 'react'
import { useRouter } from 'next/navigation'
import { Typography } from '@mui/material'
import { PageContainer } from '@/components/admin/PageContainer'
import { ListSkeleton } from '@/components/common/ListSkeleton'

/** 旧 URL。送信履歴タブへ転送する（SOCAIAGENT-918）。 */
export default function CompanyPortalScoutsPage() {
  const router = useRouter()

  useEffect(() => {
    router.replace('/company-portal/students?tab=history')
  }, [router])

  return (
    <PageContainer maxWidth={800}>
      <Typography variant="h4" component="h1" fontWeight="bold" sx={{ mb: 3 }}>
        送信履歴へ移動中
      </Typography>
      <ListSkeleton rows={3} label="送信履歴タブへ移動しています" />
    </PageContainer>
  )
}

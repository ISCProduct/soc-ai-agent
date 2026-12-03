'use client'

import { useEffect } from 'react'
import dynamic from 'next/dynamic'
import { useParams } from 'next/navigation'
import { Alert, Box, Stack, Typography } from '@mui/material'
import { authService } from '@/lib/auth'
import { AdminPageHeader } from '@/components/admin/AdminPageHeader'
import { AdminPanel } from '@/components/admin/AdminPanel'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'
import { CompanyAspectTabs } from '@/components/admin/CompanyAspectTabs'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { useCompanyRelations } from './useCompanyRelations'
import { RelationFetchBar } from './components/RelationFetchBar'
import { RelationListPanel } from './components/RelationListPanel'
import { MarketInfoPanel } from './components/MarketInfoPanel'
import { FetchDetailsAccordion } from './components/FetchDetailsAccordion'

const CompanyRelationGraph = dynamic(() => import('@/components/admin/CompanyRelationGraph'), {
  ssr: false,
  loading: () => (
    <Box sx={{ py: 4, textAlign: 'center', color: 'text.secondary' }}>
      相関図を読み込み中...
    </Box>
  ),
})

// 取得・保存・一覧の編集は useCompanyRelations、帯・一覧・市場情報・詳しい取得情報は components/ に分けている（SOCAIAGENT-552）
export default function PageContent() {
  const params = useParams()
  const id = params.id as string

  useEffect(() => {
    const user = authService.getStoredUser()
    if (!user?.is_admin && !user?.is_staff) window.location.href = '/'
  }, [])

  const r = useCompanyRelations(id)
  const numericId = Number(id)

  return (
    <PageContainer maxWidth={ADMIN_PAGE_WIDTH.full}>
      <AdminPageHeader
        title={`${r.name || '企業'}（関連企業）`}
        description="関連企業のつながりを図で確認し、必要なら一覧で修正して保存します。"
        backHref="/admin/companies"
        backAriaLabel="企業一覧に戻る"
      />

      <CompanyAspectTabs companyId={id} active="relations" industry={r.industry} />
      <ErrorAlert error={r.error} />
      {r.success && (
        <Alert severity="success" sx={{ mb: 2 }} onClose={() => r.setSuccess('')}>
          {r.success}
        </Alert>
      )}
      {r.previewPending && (
        <Alert severity="info" sx={{ mb: 2 }}>
          まだ下書きの取得結果です。内容を確認してから「確定して保存」を押してください。下書きの間は上の相関図は更新されません。
        </Alert>
      )}

      <RelationFetchBar
        relationsFetchedAt={r.relationsFetchedAt}
        previewPending={r.previewPending}
        canFetch={Boolean(r.name.trim())}
        busy={r.busy}
        aiLoading={r.aiLoading}
        confirmLoading={r.confirmLoading}
        forceLoading={r.forceLoading}
        onAiFetch={r.handleAiFetch}
        onConfirmSave={r.handleConfirmSave}
        onForceFetchAndSave={r.handleForceFetchAndSave}
      />

      <Stack spacing={2.5}>
        <AdminPanel
          title="関連企業のつながり"
          headerRight={
            <Typography variant="body2" color="text.secondary">
              保存済みの資本関係を図で表示します
            </Typography>
          }
        >
          <Box sx={{ px: { xs: 1.5, sm: 2 }, py: 2 }}>
            {Number.isFinite(numericId) && numericId > 0 ? (
              <CompanyRelationGraph key={r.graphRefreshKey} companyId={numericId} />
            ) : (
              <Typography variant="body2" color="text.secondary">
                企業を読み込み中です…
              </Typography>
            )}
          </Box>
        </AdminPanel>

        <Box
          sx={{
            display: 'grid',
            gridTemplateColumns: { xs: '1fr', lg: 'minmax(0, 1.6fr) minmax(280px, 0.9fr)' },
            gap: 2.5,
            alignItems: 'start',
          }}
        >
          <RelationListPanel
            relations={r.relations}
            busy={r.busy}
            onAdd={r.addRelation}
            onUpdate={r.updateRelation}
            onRemove={r.removeRelation}
          />

          <Stack spacing={2.5}>
            <MarketInfoPanel marketInfo={r.marketInfo} onChange={r.setMarketInfo} />
            <FetchDetailsAccordion
              sourceType={r.sourceType}
              confidence={r.lastFetchConfidence}
              modelUsed={r.lastModelUsed}
              relationsFetchedAt={r.relationsFetchedAt}
            />
          </Stack>
        </Box>
      </Stack>
    </PageContainer>
  )
}

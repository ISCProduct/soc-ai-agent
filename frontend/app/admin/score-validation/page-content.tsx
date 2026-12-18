'use client'

import { useEffect, useState } from 'react'
import {
  Box,
  Paper,
  Tab,
  Tabs,
} from '@mui/material'
import { useRequirePlatformAdmin } from '@/lib/admin/use-require-platform-admin'
import { useRequireAdminRole } from '@/app/admin/hooks/useRequireAdminRole'
import { AdminPageHeader } from '@/components/admin/AdminPageHeader'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'
import { CorrelationTab } from './components/CorrelationTab'
import { PhaseMetricsTab } from './components/PhaseMetricsTab'
import { ABTestTab } from './components/ABTestTab'
import { CalibrationTab } from './components/CalibrationTab'
import { PageLoading } from '@/components/common/PageLoading'

// タブごとの中身は components/ に分けている（SOCAIAGENT-541）。型は types.ts。

// ── メインページ ──────────────────────────────────────────────────────────

export default function PageContent() {
  const user = useRequireAdminRole('admin')
  return user ? <AuthorizedPageContent adminEmail={user.email} /> : null
}

function AuthorizedPageContent({ adminEmail }: { adminEmail: string }) {
  const platformReady = useRequirePlatformAdmin()
  const [tab, setTab] = useState(0)
  // null = 認証ヘッダー未初期化。空オブジェクトのまま子タブへ渡すと
  // ヘッダー確定前にfetchが走り401になるため、確定するまでタブ本体を描画しない。
  const [headers, setHeaders] = useState<Record<string, string> | null>(null)

  useEffect(() => {
    if (!platformReady) return
    setHeaders({ 'X-Admin-Email': adminEmail })
  }, [platformReady, adminEmail])

  if (!platformReady) return null

  return (
    <PageContainer maxWidth={ADMIN_PAGE_WIDTH.wide}>
      <AdminPageHeader
        title="スコア精度検証"
        backHref="/admin"
      />

      <Paper elevation={0} sx={{ border: '1px solid', borderColor: 'divider', borderRadius: 1 }}>
        <Tabs value={tab} onChange={(_, v) => setTab(v)} sx={{ borderBottom: 1, borderColor: 'divider', px: 2 }}>
          <Tab label="相関分析" />
          <Tab label="フェーズ別メトリクス" />
          <Tab label="A/Bテスト管理" />
          <Tab label="キャリブレーション" />
        </Tabs>
        <Box p={3}>
          {headers === null ? (
            <PageLoading message="スコア検証を読み込み中" fullScreen={false} showBrand={false} />
          ) : (
            <>
              {tab === 0 && <CorrelationTab headers={headers} />}
              {tab === 1 && <PhaseMetricsTab headers={headers} />}
              {tab === 2 && <ABTestTab headers={headers} />}
              {tab === 3 && <CalibrationTab headers={headers} />}
            </>
          )}
        </Box>
      </Paper>
    </PageContainer>
  )
}

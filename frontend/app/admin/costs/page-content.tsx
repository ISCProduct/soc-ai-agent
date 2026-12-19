'use client'

import { useState } from 'react'
import { useRequireAdminRole } from '@/app/admin/hooks/useRequireAdminRole'
import Link from 'next/link'
import { Alert, Box, Button, IconButton, Tooltip, Typography } from '@mui/material'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import InfoOutlinedIcon from '@mui/icons-material/InfoOutlined'
import { useRequirePlatformAdmin } from '@/lib/admin/use-require-platform-admin'
import { AIBudgetSettings } from '@/components/admin/AIBudgetSettings'
import { PageLoading } from '@/components/common/PageLoading'
import { aggregateCosts } from './cost-aggregation'
import { BreakdownFilter, DayRangeFilter } from './components/cost-filters'
import { CostChart } from './components/cost-chart'
import { CostKpis } from './components/cost-kpis'
import { SectionCard } from './components/cost-section'
import {
  BreakdownTable,
  DailyCostTable,
  MonthlyCostTable,
  RealtimeDailyCostTable,
  RealtimeUserCostTable,
} from './components/cost-tables'
import { ModelCostBreakdown } from './components/model-cost-breakdown'
import type { BreakdownAxis, DayRange } from './cost-types'
import { useCostData } from './hooks/useCostData'

export default function PageContent() {
  const user = useRequireAdminRole('admin')
  return user ? <AuthorizedPageContent adminEmail={user.email} /> : null
}

function AuthorizedPageContent({ adminEmail }: { adminEmail: string }) {
  const platformReady = useRequirePlatformAdmin()
  const [dailyDays, setDailyDays] = useState<DayRange>(30)
  const [breakdownAxis, setBreakdownAxis] = useState<BreakdownAxis>('feature')

  const { summary, daily, monthly, realtimeDaily, breakdown, loading, pending, error, clearError } =
    useCostData(platformReady ? adminEmail : '', dailyDays, breakdownAxis)

  if (!platformReady) return null

  const totals = aggregateCosts(summary, daily, realtimeDaily)

  return (
    <Box sx={{ maxWidth: 1100, mx: 'auto', width: '100%', p: { xs: 2, sm: 3, md: 4 } }}>
      <Box
        sx={{
          display: 'flex',
          flexDirection: { xs: 'column', sm: 'row' },
          alignItems: { sm: 'flex-start' },
          justifyContent: 'space-between',
          gap: 1,
          mb: 3,
        }}
      >
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5 }}>
          <IconButton component={Link} href="/admin" aria-label="戻る">
            <ArrowBackIcon />
          </IconButton>
          <Typography variant="h5" component="h1" fontWeight={700}>
            APIコストモニタリング
          </Typography>
        </Box>
        {loading && (
          <PageLoading
            message="コストを読み込み中"
            fullScreen={false}
            showBrand={false}
            spinnerSize={20}
            sx={{ flex: 'none', minHeight: 0, width: 'auto', flexDirection: 'row', alignSelf: 'flex-start', gap: 1 }}
          />
        )}
      </Box>

      {error && (
        <Alert
          severity="error"
          sx={{ mb: 2 }}
          action={
            <Button color="inherit" size="small" onClick={clearError}>
              閉じる
            </Button>
          }
        >
          {error}
        </Alert>
      )}

      <AIBudgetSettings />
      <CostKpis dailyDays={dailyDays} totals={totals} />

      <SectionCard
        title="日次コスト推移"
        action={<DayRangeFilter value={dailyDays} onChange={setDailyDays} />}
      >
        <CostChart data={daily} labelKey="date" pending={pending} />
        <DailyCostTable daily={daily} pending={pending} />
      </SectionCard>

      <SectionCard title="月次コスト推移（過去12ヶ月）">
        <CostChart data={monthly} labelKey="month" pending={pending} />
        <MonthlyCostTable monthly={monthly} pending={pending} />
      </SectionCard>

      <SectionCard
        title={
          <>
            Realtime 利用状況
            <Tooltip title="コスト計算方法: トークン使用量が記録されている場合はトークンベース（音声入力 $100/1M・出力 $200/1M、テキスト入力 $5/1M・出力 $15/1M）、記録がない場合は時間ベース（INTERVIEW_COST_PER_MIN_USD × 利用分数）で算出します。">
              <IconButton size="small" aria-label="Realtime のコストの計算方法">
                <InfoOutlinedIcon fontSize="small" />
              </IconButton>
            </Tooltip>
          </>
        }
        subtitle={`過去${dailyDays}日合計: $${totals.realtimeDailyCost.toFixed(4)}`}
      >
        <CostChart data={realtimeDaily} labelKey="date" pending={pending} />
        <RealtimeDailyCostTable realtimeDaily={realtimeDaily} pending={pending} />
      </SectionCard>

      <SectionCard title="Realtime ユーザー別利用（過去30日）">
        <RealtimeUserCostTable realtimeUsers={totals.realtimeUsers} pending={pending} />
      </SectionCard>

      {/* 利用量の内訳（#1294）。ローカル推論はコスト0なので、件数とレイテンシで効果を見る */}
      <SectionCard
        title={`AI利用量の内訳（過去${dailyDays}日）`}
        action={<BreakdownFilter value={breakdownAxis} onChange={setBreakdownAxis} />}
      >
        <BreakdownTable breakdown={breakdown} breakdownAxis={breakdownAxis} pending={pending} />
      </SectionCard>

      <SectionCard title="モデル別コスト内訳（過去30日）" last>
        <ModelCostBreakdown models={summary?.model_breakdown ?? []} maxDailyModel={totals.maxDailyModel} pending={pending} />
      </SectionCard>
    </Box>
  )
}

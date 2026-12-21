'use client'

import { Suspense, useLayoutEffect, useRef } from 'react'
import Link from 'next/link'
import { useRouter, useSearchParams } from 'next/navigation'
import dynamic from 'next/dynamic'
import { Box, Button, Typography } from '@mui/material'
import ArrowBack from '@mui/icons-material/ArrowBack'
import { StudentHeaderActions } from '@/components/layout/GlobalNavMenu'
import { useStudentTheme } from '@/components/providers/MuiProvider'
import { CompanyPicker } from '@/components/diagram/explorer/CompanyPicker'
import { BottomNavSpacer } from '@/components/common/BottomNavSpacer'
import { PageLoading } from '@/components/common/PageLoading'
import { UI } from '@/lib/design/tokens'

const CorrelationExplorer = dynamic(() => import('@/components/diagram/explorer/CorrelationExplorer'), {
  ssr: false, loading: () => <PageLoading message="企業相関図を準備しています…" />,
})

function CorrelationDiagramContent() {
  const router = useRouter()
  const searchParams = useSearchParams()
  const rawId = searchParams.get('company_id')
  const companyId = rawId && /^[1-9]\d*$/.test(rawId) && Number.isSafeInteger(Number(rawId)) ? Number(rawId) : null
  const mainRef = useRef<HTMLElement>(null)
  const { mode: displayMode } = useStudentTheme()
  useLayoutEffect(() => {
    mainRef.current?.scrollTo({ top: 0, behavior: 'instant' })
  }, [companyId])

  function focusCompany(id: number | null, mode?: 'capital' | 'business') {
    const params = new URLSearchParams(searchParams.toString())
    if (id === null) params.delete('company_id'); else params.set('company_id', String(id))
    if (mode) params.set('diagram_type', mode)
    else params.delete('diagram_type')
    const href = `/correlation-diagram${params.size ? `?${params}` : ''}`
    // 一覧に戻る操作は履歴を増やさず、相関図との往復を防ぐ。
    if (id === null) router.replace(href, { scroll: false })
    else router.push(href, { scroll: false })
  }
  return <Box sx={{ height: '100dvh', display: 'flex', bgcolor: UI.field, color: UI.ink, overflow: 'hidden',
    ...(displayMode === 'comfortable' ? { '--ui-mark': '#0077ad', '--ui-paper': '#f5f8fb', '--ui-rule': '#cbd5e1', '--correlation-origin-bg': '#fff7de', '--correlation-origin-border': '#a66a00' } : {}),
    '& main .MuiButton-root:not(.MuiButton-contained)': { color: UI.mark }, '& main > :not(header) .MuiButton-root': { borderRadius: '12px' },
    '& .MuiButton-contained': { bgcolor: UI.mark, color: '#fff' },
    '& main .MuiTabs-indicator': { bgcolor: UI.mark }, '& main .MuiTab-root.Mui-selected': { color: UI.mark },
  }}>
    <Box component="main" ref={mainRef} sx={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', overflowY: 'auto', px: { xs: 2, md: 4 }, pt: 1, pb: { xs: 0, md: 3 }, '& button': { minHeight: 44 } }}>
      <Box component="header" sx={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'center', gap: 1, mb: 1, minHeight: 48, flexShrink: 0 }}>
        {companyId === null ? (
          <Button component={Link} href="/" startIcon={<ArrowBack />} sx={{ minHeight: 44 }}>ホームへ戻る</Button>
        ) : (
          <Button startIcon={<ArrowBack />} onClick={() => focusCompany(null)}>企業の選択へ戻る</Button>
        )}
        <Box sx={{ display: { xs: 'flex', md: 'none' }, alignItems: 'center', gap: 1, ml: 'auto' }}>
          <StudentHeaderActions />
        </Box>
      </Box>
      <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 1, mb: 1, flexShrink: 0 }}>
        <Typography component="h1" sx={{ fontSize: { xs: 24, md: 28 }, fontWeight: 700, lineHeight: 1.5 }}>企業相関図</Typography>
      </Box>
      {companyId === null ? <CompanyPicker onSelect={focusCompany} /> : <CorrelationExplorer companyId={companyId} onFocus={focusCompany} initialMode={searchParams.get('diagram_type') === 'business' ? 'business' : 'capital'} />}
      <Box sx={{ flexShrink: 0 }}><BottomNavSpacer /></Box>
    </Box>
  </Box>
}

export default function PageContent() {
  return <Suspense fallback={<PageLoading message="企業相関図を準備しています…" />}><CorrelationDiagramContent /></Suspense>
}

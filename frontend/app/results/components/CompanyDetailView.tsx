'use client'

import {
  Box,
  Paper,
  Typography,
  Button,
  Card,
  CardContent,
  Stack,
  Chip,
  Tabs,
  Tab,
} from '@mui/material'
import { ArrowBack, LocationOn, People, TrendingUp as TrendingUpIcon } from '@mui/icons-material'
import dynamic from 'next/dynamic'
import type { CapitalRelation, CompanyMarketInfo } from '@/lib/company/data'
import type { Company } from '../types'
import { industryLabel, locationLabel } from '../utils'
import { CONTENT_MAX_WIDTH, UI } from '@/lib/design/tokens'
import { TabPanel, tabA11yProps } from '@/components/common/TabPanel'
import { PageLoading } from '@/components/common/PageLoading'

const DETAIL_TABS_ID = 'company-detail'

const CompanyRelationDiagram = dynamic(() => import('./CompanyRelationDiagram'), {
  ssr: false,
  loading: () => (
    <PageLoading message="企業の関係図を読み込み中" fullScreen={false} sx={{ minHeight: { xs: 320, sm: 450, md: 600 } }} />
  ),
})

export interface CompanyDetailViewProps {
  company: Company
  detailTab: number
  onDetailTabChange: (tab: number) => void
  onBack: () => void
  relations: CapitalRelation[]
  marketInfo: CompanyMarketInfo[]
  diagramLoading: boolean
  diagramError: string | null
}

/**
 * 選択企業の詳細（基本情報 / 資本関連図 / ビジネス関連図）。
 */
export default function CompanyDetailView({
  company,
  detailTab,
  onDetailTabChange,
  onBack,
  relations,
  marketInfo,
  diagramLoading,
  diagramError,
}: CompanyDetailViewProps) {
  return (
    <Box sx={{
      height: 'var(--student-content-height, 100dvh)',
      display: 'flex',
      flexDirection: 'column',
      overflow: 'hidden',
      backgroundColor: UI.paper,
    }}>
      {/* ヘッダー。帯は全幅、中身は本文と同じ列に揃える（一覧側と同じ扱い）。 */}
      <Box sx={{
        px: { xs: 2, sm: 3 },
        py: { xs: 2, sm: 3 },
        borderBottom: `1px solid ${UI.rule}`,
        backgroundColor: UI.paper,
        flexShrink: 0,
      }}>
        <Box sx={{ maxWidth: CONTENT_MAX_WIDTH, mx: 'auto', width: '100%' }}>
          <Button variant="outlined" startIcon={<ArrowBack />} onClick={onBack}>
            企業一覧に戻る
          </Button>
        </Box>
      </Box>

      {/* 企業詳細コンテンツ */}
      <Box sx={{
        flexGrow: 1,
        overflowY: 'auto',
        p: { xs: 2, sm: 3 },
        backgroundColor: UI.paper,
      }}>
        <Box sx={{ maxWidth: CONTENT_MAX_WIDTH, mx: 'auto' }}>
          <Card elevation={0} sx={{ border: `1px solid ${UI.rule}`, borderRadius: 1 }}>
            <CardContent sx={{ p: { xs: 2, sm: 4 } }}>
              {/* 企業名とマッチスコア */}
              <Box sx={{ display: 'flex', flexDirection: { xs: 'column', sm: 'row' }, justifyContent: 'space-between', alignItems: { xs: 'flex-start', sm: 'flex-start' }, mb: 3, gap: 1 }}>
                <Box>
                  {/* 詳細を開いている間は一覧（と、その h1）を出さないので、企業名を主見出しにする（SOCAIAGENT-1021） */}
                  <Typography variant="h4" component="h1" fontWeight="bold" gutterBottom sx={{ typography: { xs: 'h5', sm: 'h4' } }}>
                    {company.name}
                  </Typography>
                  <Typography variant="h6" component="p" color="text.secondary">
                    {industryLabel(company)}
                  </Typography>
                </Box>
                <Box sx={{ textAlign: { xs: 'left', sm: 'right' }, display: 'flex', alignItems: 'center', gap: 1, flexDirection: { xs: 'row', sm: 'column' } }}>
                  {/* 適合度の数字は一覧の FitScore と同じ variant に揃える。 */}
                  <Typography variant="h5" component="p" sx={{
                    fontWeight: 700, color: UI.ink,
                    fontVariantNumeric: 'tabular-nums', lineHeight: 1,
                  }}>
                    {company.matchScore}
                  </Typography>
                  <Typography variant="body1" color="text.secondary">
                    適合度
                  </Typography>
                </Box>
              </Box>

              {/* タブ */}
              <Box sx={{ borderBottom: 1, borderColor: 'divider', mb: 3 }}>
                <Tabs value={detailTab} onChange={(_e, newValue: number) => onDetailTabChange(newValue)}>
                  <Tab label="基本情報" {...tabA11yProps(DETAIL_TABS_ID, 0)} />
                  <Tab label="資本関連図" {...tabA11yProps(DETAIL_TABS_ID, 1)} />
                  <Tab label="ビジネス関連図" {...tabA11yProps(DETAIL_TABS_ID, 2)} />
                </Tabs>
              </Box>

              {/* タブ0: 基本情報 */}
              <TabPanel idPrefix={DETAIL_TABS_ID} value={0} selectedValue={detailTab}>
                <Box sx={{ mb: 4 }}>
                  <Typography variant="h6" component="h2" fontWeight="bold" gutterBottom>
                    📍 基本情報
                  </Typography>
                  <Stack spacing={2}>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                      <LocationOn color="action" />
                      <Typography variant="body1">
                        <strong>所在地:</strong> {locationLabel(company)}
                      </Typography>
                    </Box>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                      <People color="action" />
                      <Typography variant="body1">
                        <strong>従業員数:</strong> {company.employees}
                      </Typography>
                    </Box>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                      <TrendingUpIcon color="action" />
                      <Typography variant="body1">
                        <strong>業種:</strong> {industryLabel(company)}
                      </Typography>
                    </Box>
                  </Stack>
                </Box>

                {/*
                  絵文字見出しとグレーの箱をやめた。
                  ここは読ませる本文なので、箱で囲うと引用のように見えて
                  かえって読み飛ばされる。見出しの重さと行長で階層を作る。
                */}
                <Box sx={{ mb: 4 }}>
                  <Typography variant="h6" component="p" sx={{ fontWeight: 700, color: UI.ink, mb: 1 }}>
                    この企業をすすめる理由
                  </Typography>
                  <Typography variant="body1" sx={{ lineHeight: 1.9, color: UI.ink, maxWidth: '68ch' }}>
                    {company.description}
                  </Typography>
                </Box>

                {company.techStack && company.techStack.length > 0 && (
                  <Box sx={{ mb: 4 }}>
                    <Typography variant="h6" component="h2" fontWeight="bold" gutterBottom>
                      🛠️ 技術スタック
                    </Typography>
                    <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                      {company.techStack.map((tech, i) => (
                        <Chip
                          key={i}
                          label={tech}
                          color="primary"
                          variant="filled"
                          sx={{ typography: 'caption', py: 2.5 }}
                        />
                      ))}
                    </Stack>
                  </Box>
                )}

                {company.tags && company.tags.length > 0 && (
                  <Box sx={{ mb: 4 }}>
                    <Typography variant="h6" component="h2" fontWeight="bold" gutterBottom>
                      🏷️ 企業タグ
                    </Typography>
                    <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                      {company.tags.map((tag, i) => (
                        <Chip key={i} label={tag} variant="outlined" />
                      ))}
                    </Stack>
                  </Box>
                )}
              </TabPanel>

              {/* タブ1: 資本関連図 */}
              <TabPanel idPrefix={DETAIL_TABS_ID} value={1} selectedValue={detailTab}>
                <CompanyRelationDiagram
                  companyId={company.id}
                  type="capital"
                  relations={relations}
                  marketInfo={marketInfo}
                  loading={diagramLoading}
                  error={diagramError}
                />
              </TabPanel>

              {/* タブ2: ビジネス関連図 */}
              <TabPanel idPrefix={DETAIL_TABS_ID} value={2} selectedValue={detailTab}>
                <CompanyRelationDiagram
                  companyId={company.id}
                  type="business"
                  relations={relations}
                  marketInfo={marketInfo}
                  loading={diagramLoading}
                  error={diagramError}
                />
              </TabPanel>
            </CardContent>
          </Card>
        </Box>
      </Box>
    </Box>
  )
}

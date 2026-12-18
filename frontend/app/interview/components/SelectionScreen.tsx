'use client'

import { Box, IconButton, Typography } from '@mui/material'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import PsychologyIcon from '@mui/icons-material/Psychology'
import { UI } from '@/lib/design/tokens'
import { useInterviewCompanySelection } from '../hooks/useInterviewCompanySelection'
import CompanyList from './selection/CompanyList'
import InterviewSettings from './selection/InterviewSettings'
import SelectedCompanyCard from './selection/SelectedCompanyCard'
import type { SelectionScreenProps } from './selection/types'

export { arrowKeyTarget } from './selection/selectionKeyboard'
export type { CompanyHints, SelectionScreenProps } from './selection/types'

// ヘッダー帯と本文の列幅。#1761のCONTENT_MAX_WIDTH(1200)とは別に、
// この画面は本文が896で設計されているため専用の定数にする（#1784 レビュー指摘）。
// 一方だけ変更すると今回直した列ずれが再発するので、両箇所でこの定数を使う。
const SELECTION_CONTENT_MAX_WIDTH = 896

export default function SelectionScreen({
  user,
  onBack,
  interviewCompany,
  setInterviewCompany,
  companySourceTab,
  setCompanySourceTab,
  companySearch,
  setCompanySearch,
  allCompanies,
  setAllCompanies,
  companiesLoading,
  companiesLoadError,
  onRetryCompaniesLoad,
  webSearchError,
  onRetryWebSearch,
  webSearchResults,
  setWebSearchResults,
  webSearchLoading,
  positionCategory,
  setPositionCategory,
  selectedPosition,
  setSelectedPosition,
  companyHints,
  hintsLoading,
  hintsError = null,
  onRetryHints = () => {},
  questionDurationSeconds,
  onStartInterview,
  companyPositions = [],
  interviewStage = '',
  setInterviewStage = () => {},
  companyPositionsError = false,
  onRetryCompanyPositions = () => {},
  scheduleError = false,
  onRetrySchedule = () => {},
}: SelectionScreenProps) {
  const { changeSource, changeSearch, selectWebCompany, handleStartInterview } = useInterviewCompanySelection({
    companySourceTab,
    setCompanySourceTab,
    companySearch,
    setCompanySearch,
    allCompanies,
    setAllCompanies,
    setWebSearchResults,
    interviewCompany,
    setInterviewCompany,
    onStartInterview,
  })

  return (
    <Box sx={{ minHeight: '100vh', bgcolor: UI.paper }}>
      {/* Header。
          帯（背景と区切り線）は全幅のまま、中身は本文の列幅(maxWidth:896)に
          揃えて中央寄せする。帯の中身を直接 flex で左右に広げていたため、
          本文側が中央寄せの列に収まる広い画面ほど左端がずれていた(#1784)。 */}
      <Box component="header" sx={{ px: { xs: 2, sm: 3, lg: 10 }, py: 2, bgcolor: UI.field, borderBottom: `1px solid ${UI.ruleSoft}` }}>
        <Box data-testid="selection-header-row" sx={{ maxWidth: SELECTION_CONTENT_MAX_WIDTH, mx: 'auto', width: '100%', display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
          <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, minWidth: 0, flex: 1 }}>
            <Box sx={{ color: UI.mark, display: 'flex', alignItems: 'center', flexShrink: 0 }}>
              <PsychologyIcon sx={{ fontSize: 32 }} />
            </Box>
            {/* 13文字あるので、縮み代(minWidth:0)を与えないと右の戻る/アバターを画面外へ押し出す。 */}
            <Typography noWrap sx={{ fontWeight: 700, fontSize: { xs: 16, sm: 20 }, color: UI.ink }}>IT業界キャリアエージェント</Typography>
          </Box>
          <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, flexShrink: 0 }}>
            <IconButton sx={{ bgcolor: UI.tint, color: UI.inkSoft }} size="small" onClick={onBack} aria-label="前の画面へ戻る">
              <ArrowBackIcon fontSize="small" />
            </IconButton>
            <Box sx={{ width: 40, height: 40, borderRadius: '50%', bgcolor: `color-mix(in srgb, ${UI.mark} 19%, transparent)`, border: `1px solid color-mix(in srgb, ${UI.mark} 31%, transparent)`, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
              <Typography sx={{ fontWeight: 700, color: UI.mark, fontSize: 14 }}>
                {(user.name || 'U').charAt(0).toUpperCase()}
              </Typography>
            </Box>
          </Box>
        </Box>
      </Box>

      {/* Main */}
      <Box component="main" sx={{ display: 'flex', justifyContent: 'center', py: { xs: 3, sm: 5 }, px: { xs: 2, sm: 3, lg: 10 } }}>
        <Box sx={{ maxWidth: SELECTION_CONTENT_MAX_WIDTH, width: '100%', display: 'flex', flexDirection: 'column', gap: 4 }}>

          {/* Step indicator + Title */}
          <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1 }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5 }}>
              <Typography sx={{ color: UI.mark, fontWeight: 600, fontSize: 13, textTransform: 'uppercase', letterSpacing: 1 }}>
                Step 1 / 3
              </Typography>
              <Box sx={{ height: 4, width: 96, bgcolor: UI.ruleSoft, borderRadius: 9999, overflow: 'hidden' }}>
                <Box sx={{ height: '100%', width: '33%', bgcolor: UI.mark }} />
              </Box>
            </Box>
            <Typography variant="h4" component="h1" sx={{ fontWeight: 700, color: UI.ink, fontSize: { xs: '1.4rem', sm: '2.125rem' } }}>練習する企業・職種を選ぶ</Typography>
            <Typography sx={{ color: UI.inkFaint, fontSize: 15 }}>
              志望企業と職種を選択して、AIが面接内容をカスタマイズします。
            </Typography>
          </Box>

          {/* 3-col grid */}
          <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', md: '2fr 1fr' }, gap: 4, alignItems: 'start' }}>

            {/* Left: Company + Position */}
            <Box sx={{ display: 'flex', flexDirection: 'column', gap: 3 }}>

              <CompanyList
                companySourceTab={companySourceTab}
                companySearch={companySearch}
                interviewCompany={interviewCompany}
                allCompanies={allCompanies}
                companiesLoading={companiesLoading}
                companiesLoadError={companiesLoadError}
                onRetryCompaniesLoad={onRetryCompaniesLoad}
                webSearchResults={webSearchResults}
                webSearchLoading={webSearchLoading}
                webSearchError={webSearchError}
                onRetryWebSearch={onRetryWebSearch}
                onChangeSource={changeSource}
                onChangeSearch={changeSearch}
                onSelectCompany={setInterviewCompany}
                onSelectWebCompany={selectWebCompany}
              />
              <InterviewSettings
                positionCategory={positionCategory}
                setPositionCategory={setPositionCategory}
                selectedPosition={selectedPosition}
                setSelectedPosition={setSelectedPosition}
                companyPositions={companyPositions}
                companyPositionsError={companyPositionsError}
                onRetryCompanyPositions={onRetryCompanyPositions}
                interviewStage={interviewStage}
                setInterviewStage={setInterviewStage}
                scheduleError={scheduleError}
                onRetrySchedule={onRetrySchedule}
              />
            </Box>

            <SelectedCompanyCard
              interviewCompany={interviewCompany}
              selectedPosition={selectedPosition}
              interviewStage={interviewStage}
              questionDurationSeconds={questionDurationSeconds}
              companyHints={companyHints}
              hintsLoading={hintsLoading}
              hintsError={hintsError}
              onRetryHints={onRetryHints}
              onStartInterview={() => { void handleStartInterview() }}
            />
          </Box>
        </Box>
      </Box>
    </Box>
  )
}

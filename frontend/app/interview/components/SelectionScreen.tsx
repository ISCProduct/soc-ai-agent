'use client'

import { useEffect, type Dispatch, type KeyboardEvent, type SetStateAction } from 'react'
import {
  Box,
  Button,
  Chip,
  CircularProgress,
  FormControlLabel,
  IconButton,
  LinearProgress,
  Paper,
  Radio,
  RadioGroup,
  Stack,
  Typography,
} from '@mui/material'
import { Alert } from '@/components/common/Alert'
import SearchIcon from '@mui/icons-material/Search'
import CheckCircleIcon from '@mui/icons-material/CheckCircle'
import WarningAmberIcon from '@mui/icons-material/WarningAmber'
import ApartmentIcon from '@mui/icons-material/Apartment'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import ArrowForwardIcon from '@mui/icons-material/ArrowForward'
import PsychologyIcon from '@mui/icons-material/Psychology'
import LightbulbIcon from '@mui/icons-material/Lightbulb'
import type { User } from '@/lib/auth'
import { interviewLimits } from '@/lib/interview'
import { POSITIONS } from '../constants'
import type { InterviewCompany, Position } from '../types'
import { INTERVIEW_STAGES, toCompanyPosition, type CompanyJobPosition, type InterviewStage } from '../interviewStage'
import { resolveCompanyByName, mergeResolvedCompany } from '../utils'
import { focusRingSx, UI } from '@/lib/design/tokens'
import { useStudentTheme } from '@/components/providers/MuiProvider'
import { SELECTION_COLORS } from '../callTokens'
import { withStableKeys } from '@/lib/list-keys'

const COMPANY_RESOLVE_DEBOUNCE_MS = 400
// ヘッダー帯と本文の列幅。#1761のCONTENT_MAX_WIDTH(1200)とは別に、
// この画面は本文が896で設計されているため専用の定数にする（#1784 レビュー指摘）。
// 一方だけ変更すると今回直した列ずれが再発するので、両箇所でこの定数を使う。
const SELECTION_CONTENT_MAX_WIDTH = 896

function activateOnEnterOrSpace(event: KeyboardEvent, action: () => void) {
  if (event.key === 'Enter' || event.key === ' ') {
    event.preventDefault()
    action()
  }
}

/**
 * 矢印キー・Home・End で移る先の位置（#2215）。端から先は反対の端へ回る。移るキーでなければ null。
 * 職種（radiogroup）と検索結果（listbox）で使う（WAI-ARIA の Radio Group / Listbox の操作に合わせる）。
 */
export function arrowKeyTarget(key: string, index: number, count: number): number | null {
  if (count <= 0) return null
  switch (key) {
    case 'ArrowDown':
    case 'ArrowRight':
      return (index + 1) % count
    case 'ArrowUp':
    case 'ArrowLeft':
      return (index - 1 + count) % count
    case 'Home':
      return 0
    case 'End':
      return count - 1
    default:
      return null
  }
}

/** 同じ親の中で、同じ role の index 番目の要素へフォーカスを移す。 */
function focusSiblingByRole(event: KeyboardEvent<HTMLElement>, role: string, index: number) {
  const items = event.currentTarget.parentElement?.querySelectorAll<HTMLElement>(`[role="${role}"]`)
  items?.[index]?.focus()
}

export interface CompanyHints {
  style_tags: string[]
  top_questions: string[]
  company_brief?: string
}

export interface SelectionScreenProps {
  user: User
  onBack: () => void
  interviewCompany: InterviewCompany | null
  setInterviewCompany: Dispatch<SetStateAction<InterviewCompany | null>>
  companySourceTab: 'db' | 'web'
  setCompanySourceTab: Dispatch<SetStateAction<'db' | 'web'>>
  companySearch: string
  setCompanySearch: Dispatch<SetStateAction<string>>
  allCompanies: InterviewCompany[]
  setAllCompanies: Dispatch<SetStateAction<InterviewCompany[]>>
  companiesLoading: boolean
  companiesLoadError: string | null
  onRetryCompaniesLoad: () => void
  webSearchError: string | null
  onRetryWebSearch: () => void
  webSearchResults: { name: string; description: string }[]
  setWebSearchResults: Dispatch<SetStateAction<{ name: string; description: string }[]>>
  webSearchLoading: boolean
  positionCategory: 'general' | 'sier'
  setPositionCategory: Dispatch<SetStateAction<'general' | 'sier'>>
  selectedPosition: Position
  setSelectedPosition: Dispatch<SetStateAction<Position>>
  companyHints: CompanyHints | null
  hintsLoading: boolean
  hintsError?: string | null
  onRetryHints?: () => void
  questionDurationSeconds: number
  onStartInterview: () => void
  /** 選んだ企業の公開中の募集職種（SOCAIAGENT-853）。無ければ従来の候補だけ */
  companyPositions?: CompanyJobPosition[]
  /** 面接の段階。'' は指定なし（従来どおりの質問） */
  interviewStage?: InterviewStage | ''
  setInterviewStage?: (stage: InterviewStage | '') => void
  /** 募集職種・予定の取得に失敗したか（正常な0件とは別）。失敗しても手で選べる */
  companyPositionsError?: boolean
  onRetryCompanyPositions?: () => void
  scheduleError?: boolean
  onRetrySchedule?: () => void
}

/**
 * SELECTION SCREEN (Step 1 of 3)
 * 志望企業・応募職種を選ぶ画面。データ取得（useEffect）は親コンポーネント側で行い、
 * このコンポーネントは受け取った props をそのまま描画する presentational component。
 */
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
  const { mode } = useStudentTheme()
  const colors = SELECTION_COLORS[mode]

  // 入力中の企業名解決は親の一覧取得と同様にデバウンスし、1文字ごとの API 連打を避ける。
  // allCompanies に名前一致がある場合は API を呼ばず、id:0 の仮選択を登録企業へ昇格させる。
  useEffect(() => {
    if (companySourceTab !== 'db') return
    const trimmed = companySearch.trim()
    if (!trimmed) return

    const local = allCompanies.find((c) => c.name === trimmed)
    if (local) {
      setInterviewCompany((prev) => {
        if (prev?.id === local.id && prev.name === local.name) return prev
        // 検索語と違う登録企業をボタンで選んでいるときは、一覧の再取得で検索語側へ戻さない
        if (prev && prev.id > 0 && prev.name !== trimmed) return prev
        return local
      })
      return
    }

    const timer = window.setTimeout(() => {
      void resolveCompanyByName(trimmed).then((resolved) => {
        setInterviewCompany((prev) => mergeResolvedCompany(prev, trimmed, resolved))
      })
    }, COMPANY_RESOLVE_DEBOUNCE_MS)

    return () => window.clearTimeout(timer)
  }, [companySearch, companySourceTab, allCompanies, setInterviewCompany])

  /**
   * デバウンス待機中にロビーへ進むと resolve がキャンセルされ id:0 のまま残るため、
   * 開始直前に登録企業解決を確定する。
   * await 中に選択が変わった場合は stale な結果で上書きしない。
   */
  const handleStartInterview = async () => {
    const trimmed = (companySearch.trim() || interviewCompany?.name || '').trim()
    if (interviewCompany && interviewCompany.id === 0 && trimmed) {
      const local = allCompanies.find((c) => c.name === trimmed)
      const resolved = local ?? await resolveCompanyByName(trimmed, interviewCompany)
      setInterviewCompany((prev) => mergeResolvedCompany(prev, trimmed, resolved))
    }
    onStartInterview()
  }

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

              {/* Company section */}
              <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid ${UI.ruleSoft}` }}>
                <Typography sx={{ fontWeight: 700, fontSize: 17, mb: 2 }}>志望企業</Typography>

                {/* Source tab toggle */}
                <Box sx={{ display: 'flex', gap: 1, mb: 2 }}>
                  <Button
                    size="small"
                    onClick={() => { setCompanySourceTab('db'); setWebSearchResults([]) }}
                    sx={{
                      px: 2, py: 0.6, borderRadius: 2, textTransform: 'none', fontWeight: 600, fontSize: 13,
                      bgcolor: companySourceTab === 'db' ? UI.mark : UI.tint,
                      color: companySourceTab === 'db' ? UI.field : UI.inkSoft,
                      '&:hover': { bgcolor: companySourceTab === 'db' ? `color-mix(in srgb, ${UI.mark} 88%, transparent)` : UI.ruleSoft },
                    }}
                  >
                    🏢 登録済みの企業から選ぶ
                  </Button>
                  <Button
                    size="small"
                    onClick={() => { setCompanySourceTab('web'); setAllCompanies([]) }}
                    sx={{
                      px: 2, py: 0.6, borderRadius: 2, textTransform: 'none', fontWeight: 600, fontSize: 13,
                      bgcolor: companySourceTab === 'web' ? UI.mark : UI.tint,
                      color: companySourceTab === 'web' ? UI.field : UI.inkSoft,
                      '&:hover': { bgcolor: companySourceTab === 'web' ? `color-mix(in srgb, ${UI.mark} 88%, transparent)` : UI.ruleSoft },
                    }}
                  >
                    Webから探す
                  </Button>
                </Box>

                {/* Search / direct input */}
                <Box sx={{ position: 'relative', mb: 2 }}>
                  <SearchIcon sx={{ position: 'absolute', left: 12, top: '50%', transform: 'translateY(-50%)', color: UI.inkFaint, fontSize: 20 }} />
                  <Box
                    component="input"
                    value={companySearch}
                    aria-label="企業名"
                    onChange={(e: React.ChangeEvent<HTMLInputElement>) => {
                      const value = e.target.value
                      const previous = companySearch.trim()
                      setCompanySearch(value)
                      if (companySourceTab !== 'db') return
                      if (value.trim()) {
                        const local = allCompanies.find((c) => c.name === value.trim())
                        if (local) {
                          setInterviewCompany(local)
                        } else {
                          // 即時は id=0 の仮選択。DB 解決は上記 useEffect でデバウンス
                          setInterviewCompany({ id: 0, name: value.trim() })
                        }
                        return
                      }
                      // 空にしたら、入力から作られた選択（id:0 の仮選択、または名前が直前の検索語と同じもの）を外す。
                      // ボタンで選んだ企業（名前が検索語と違う）は残す。
                      setInterviewCompany((prev) => (prev && (prev.id === 0 || prev.name === previous) ? null : prev))
                    }}
                    placeholder={companySourceTab === 'web' ? '企業名を入力して検索' : '企業名を入力、または下のリストから選択'}
                    sx={{
                      width: '100%', pl: '40px', pr: 2, py: 1.5,
                      bgcolor: UI.tint, border: `1px solid ${UI.ruleSoft}`,
                      borderRadius: 2, fontSize: 14, color: UI.ink,
                      boxSizing: 'border-box',
                      // 以前は outline を消し、薄い影（青 13%）だけを出していたため、フォーカスが見えにくかった（#2219）。
                      '&:focus': { borderColor: UI.mark },
                      '&:focus-visible': focusRingSx(),
                      fontFamily: 'inherit',
                    }}
                  />
                </Box>

                {/* Manual entry / unresolved company warning (#567) */}
                {interviewCompany && interviewCompany.id === 0 && interviewCompany.name.trim() && (
                  <Box sx={{ mb: 2, p: 1.5, borderRadius: 2, bgcolor: colors.manualBg, border: '1px solid', borderColor: colors.manualBorder, display: 'flex', alignItems: 'flex-start', gap: 1 }}>
                    <WarningAmberIcon sx={{ color: colors.manualIcon, fontSize: 18, mt: 0.2, flexShrink: 0 }} />
                    <Box>
                      <Typography sx={{ fontSize: 13, color: colors.manualTitle, fontWeight: 600 }}>
                        「{interviewCompany.name}」は企業管理に未登録です
                      </Typography>
                      <Typography sx={{ fontSize: 12, color: colors.manualBody, mt: 0.5, lineHeight: 1.5 }}>
                        カスタム質問・深掘り追質問は、企業管理に登録された企業を選択した場合のみ利用できます。一般的な面接練習は可能です。
                      </Typography>
                    </Box>
                  </Box>
                )}
                {interviewCompany && interviewCompany.id > 0 && companySourceTab !== 'db' && (
                  <Box sx={{ mb: 2, p: 1.5, borderRadius: 2, bgcolor: `color-mix(in srgb, ${UI.mark} 3%, transparent)`, border: `1px solid color-mix(in srgb, ${UI.mark} 19%, transparent)`, display: 'flex', alignItems: 'center', gap: 1 }}>
                    <CheckCircleIcon sx={{ color: UI.mark, fontSize: 18 }} />
                    <Typography sx={{ fontSize: 13, color: UI.mark, fontWeight: 600 }}>
                      企業管理の「{interviewCompany.name}」と一致しました（カスタム質問・深掘りが有効）
                    </Typography>
                  </Box>
                )}

                {/* DB mode: Company chips from DB */}
                {companySourceTab === 'db' && (
                  <>
                    <Typography sx={{ fontSize: 12, color: UI.inkFaint, mb: 1 }}>登録企業から選択</Typography>
                    {companiesLoading ? (
                      <LinearProgress sx={{ borderRadius: 1 }} />
                    ) : (
                      <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1.5 }}>
                        {/* allCompanies はサーバ側検索済みのため、追加のクライアントフィルタは不要 */}
                        {allCompanies.map(c => {
                          const isSelected = interviewCompany?.id === c.id
                          return (
                            <Button
                              key={c.id}
                              size="small"
                              aria-pressed={isSelected}
                              onClick={() => setInterviewCompany(c)}
                              startIcon={isSelected ? <CheckCircleIcon sx={{ fontSize: '16px !important' }} /> : undefined}
                              sx={{
                                px: 2, py: 0.8, borderRadius: 2, fontWeight: 500, fontSize: 13,
                                textTransform: 'none',
                                bgcolor: isSelected ? UI.mark : UI.tint,
                                color: isSelected ? UI.field : UI.inkSoft,
                                '&:hover': { bgcolor: isSelected ? `color-mix(in srgb, ${UI.mark} 88%, transparent)` : UI.ruleSoft },
                              }}
                            >
                              {c.name}
                            </Button>
                          )
                        })}
                        {companiesLoadError ? (
                          <Stack spacing={1} alignItems="flex-start">
                            <Typography sx={{ color: colors.error, fontSize: 13 }}>{companiesLoadError}</Typography>
                            <Button size="small" variant="outlined" onClick={onRetryCompaniesLoad}>
                              再試行
                            </Button>
                          </Stack>
                        ) : allCompanies.length === 0 && !companiesLoading && !companySearch.trim() ? (
                          <Typography sx={{ color: UI.inkFaint, fontSize: 13 }}>登録企業が見つかりません</Typography>
                        ) : null}
                      </Box>
                    )}
                  </>
                )}

                {/* WEB mode: web search results */}
                {companySourceTab === 'web' && (
                  <>
                    <Typography sx={{ fontSize: 12, color: UI.inkFaint, mb: 1 }}>
                      {companySearch.trim() ? '検索結果' : 'キーワードを入力してください'}
                    </Typography>
                    {webSearchLoading ? (
                      <LinearProgress sx={{ borderRadius: 1 }} />
                    ) : (
                      <Stack spacing={1} role="listbox" aria-label="検索結果">
                        {withStableKeys(webSearchResults, (r) => r.name).map(({ key, item: result }, resultIndex) => {
                          const isSelected = interviewCompany?.name === result.name
                          const selectResult = () => {
                            setCompanySearch(result.name)
                            const local = allCompanies.find((c) => c.name === result.name)
                            if (local) {
                              setInterviewCompany({ ...local, description: result.description })
                              return
                            }
                            setInterviewCompany({ id: 0, name: result.name, description: result.description })
                            void resolveCompanyByName(result.name, { description: result.description }).then((resolved) => {
                              setInterviewCompany((prev) =>
                                mergeResolvedCompany(prev, result.name, resolved),
                              )
                            })
                          }
                          return (
                            <Box
                              key={key}
                              role="option"
                              aria-selected={isSelected}
                              tabIndex={0}
                              onClick={selectResult}
                              onKeyDown={(e) => {
                                // 上下の矢印・Home・End でほかの結果へフォーカスを移す。選ぶのは Enter / Space（#2215）
                                const next = arrowKeyTarget(e.key, resultIndex, webSearchResults.length)
                                if (next !== null && e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') {
                                  e.preventDefault()
                                  focusSiblingByRole(e, 'option', next)
                                  return
                                }
                                activateOnEnterOrSpace(e, selectResult)
                              }}
                              sx={{
                                p: 1.5, borderRadius: 2, cursor: 'pointer',
                                border: `2px solid ${isSelected ? UI.mark : UI.ruleSoft}`,
                                bgcolor: isSelected ? `color-mix(in srgb, ${UI.mark} 3%, transparent)` : UI.tint,
                                transition: 'border-color 0.15s, background-color 0.15s',
                                '&:hover': { borderColor: UI.mark, bgcolor: `color-mix(in srgb, ${UI.mark} 2%, transparent)` },
                                '&:focus-visible': focusRingSx(),
                              }}
                            >
                              <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                                {isSelected && <CheckCircleIcon sx={{ color: UI.mark, fontSize: 16, flexShrink: 0 }} />}
                                <Typography sx={{ fontWeight: 600, fontSize: 14, color: UI.ink }}>{result.name}</Typography>
                              </Box>
                              {result.description && (
                                <Typography sx={{ fontSize: 12, color: UI.inkFaint, mt: 0.5, lineHeight: 1.5 }}>
                                  {result.description.slice(0, 100)}{result.description.length > 100 ? '...' : ''}
                                </Typography>
                              )}
                            </Box>
                          )
                        })}
                        {webSearchError ? (
                          <Stack spacing={1} alignItems="flex-start">
                            <Typography sx={{ color: colors.error, fontSize: 13 }}>{webSearchError}</Typography>
                            <Button size="small" variant="outlined" onClick={onRetryWebSearch}>
                              再試行
                            </Button>
                          </Stack>
                        ) : webSearchResults.length === 0 && companySearch.trim() && !webSearchLoading ? (
                          <Typography sx={{ color: UI.inkFaint, fontSize: 13 }}>検索結果が見つかりません</Typography>
                        ) : null}
                      </Stack>
                    )}
                  </>
                )}
              </Paper>

              {/* Position section */}
              <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid ${UI.ruleSoft}` }}>
                <Typography sx={{ fontWeight: 700, fontSize: 17, mb: 2 }}>応募職種</Typography>

                {companyPositionsError && (
                  <Alert
                    severity="warning"
                    role="alert"
                    sx={{ mb: 2 }}
                    action={<Button color="inherit" size="small" onClick={onRetryCompanyPositions}>再試行</Button>}
                  >
                    この企業の募集職種を読み込めませんでした。下の一覧から選んで練習できます。
                  </Alert>
                )}

                {companyPositions.length > 0 && (
                  <Box sx={{ mb: 2.5 }}>
                    <Typography id="company-positions-label" sx={{ fontWeight: 700, fontSize: 13, color: UI.inkSoft, mb: 0.5 }}>
                      この企業の募集職種
                    </Typography>
                    <RadioGroup
                      aria-labelledby="company-positions-label"
                      value={selectedPosition.id}
                      onChange={(e) => {
                        const job = companyPositions.find((p) => `job-${p.id}` === e.target.value)
                        if (job) setSelectedPosition(toCompanyPosition(job, positionCategory))
                      }}
                    >
                      {companyPositions.map((job) => (
                        <FormControlLabel key={job.id} value={`job-${job.id}`} control={<Radio size="small" />} label={job.title} />
                      ))}
                    </RadioGroup>
                    <Typography sx={{ fontSize: 12, color: UI.inkFaint, mt: 1 }}>
                      下の一覧からも選べます。
                    </Typography>
                  </Box>
                )}

                {/* Category tab */}
                <Box sx={{ display: 'flex', gap: 1, mb: 2 }}>
                  <Button
                    size="small"
                    onClick={() => {
                      setPositionCategory('general')
                      if (selectedPosition.category === 'sier') setSelectedPosition(POSITIONS[0])
                    }}
                    sx={{
                      px: 2, py: 0.6, borderRadius: 2, textTransform: 'none', fontWeight: 600, fontSize: 13,
                      bgcolor: positionCategory === 'general' ? UI.mark : UI.tint,
                      color: positionCategory === 'general' ? UI.field : UI.inkSoft,
                      '&:hover': { bgcolor: positionCategory === 'general' ? `color-mix(in srgb, ${UI.mark} 88%, transparent)` : UI.ruleSoft },
                    }}
                  >
                    💼 一般・IT職種
                  </Button>
                  <Button
                    size="small"
                    onClick={() => {
                      setPositionCategory('sier')
                      if (selectedPosition.category === 'general') {
                        const firstSier = POSITIONS.find((p) => p.category === 'sier')
                        if (firstSier) setSelectedPosition(firstSier)
                      }
                    }}
                    sx={{
                      px: 2, py: 0.6, borderRadius: 2, textTransform: 'none', fontWeight: 600, fontSize: 13,
                      bgcolor: positionCategory === 'sier' ? UI.mark : UI.tint,
                      color: positionCategory === 'sier' ? UI.field : UI.inkSoft,
                      '&:hover': { bgcolor: positionCategory === 'sier' ? `color-mix(in srgb, ${UI.mark} 88%, transparent)` : UI.ruleSoft },
                    }}
                  >
                    🏗️ SIer職種
                  </Button>
                </Box>

                <Box
                  role="radiogroup"
                  aria-label="応募職種"
                  sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr' }, gap: 1.5 }}
                >
                  {POSITIONS.filter(p => p.category === positionCategory).map((pos, posIndex, categoryPositions) => {
                    const isSelected = selectedPosition.id === pos.id
                    // Tab で入るのは選んでいる職種だけ。選んでいる職種がこの分類に無ければ先頭（#2215）
                    const hasSelectedInCategory = categoryPositions.some((p) => p.id === selectedPosition.id)
                    const isTabStop = isSelected || (!hasSelectedInCategory && posIndex === 0)
                    return (
                      <Box
                        key={pos.id}
                        role="radio"
                        aria-checked={isSelected}
                        tabIndex={isTabStop ? 0 : -1}
                        onClick={() => setSelectedPosition(pos)}
                        onKeyDown={(e) => {
                          // 矢印キー・Home・End で次の職種へ移り、そのまま選ぶ（#2215）
                          const next = arrowKeyTarget(e.key, posIndex, categoryPositions.length)
                          if (next !== null) {
                            e.preventDefault()
                            setSelectedPosition(categoryPositions[next])
                            focusSiblingByRole(e, 'radio', next)
                            return
                          }
                          activateOnEnterOrSpace(e, () => setSelectedPosition(pos))
                        }}
                        sx={{
                          position: 'relative', display: 'flex', alignItems: 'center', gap: 1.5,
                          p: 2, borderRadius: 2, cursor: 'pointer',
                          border: `2px solid ${isSelected ? UI.mark : 'transparent'}`,
                          bgcolor: isSelected ? `color-mix(in srgb, ${UI.mark} 3%, transparent)` : UI.tint,
                          transition: 'border-color 0.15s, background-color 0.15s',
                          '&:hover': { borderColor: isSelected ? UI.mark : UI.rule },
                          '&:focus-visible': focusRingSx(),
                        }}
                      >
                        <Typography sx={{ fontSize: 22 }}>{pos.icon}</Typography>
                        <Box sx={{ flex: 1 }}>
                          <Typography sx={{ fontWeight: 700, fontSize: 14, color: UI.ink }}>{pos.title}</Typography>
                          <Typography sx={{ fontSize: 12, color: UI.inkFaint }}>{pos.department}</Typography>
                        </Box>
                        <Box sx={{ position: 'absolute', right: 12, top: '50%', transform: 'translateY(-50%)' }}>
                          {isSelected
                            ? <CheckCircleIcon sx={{ color: UI.mark, fontSize: 20 }} />
                            : <Box sx={{ width: 18, height: 18, borderRadius: '50%', border: `2px solid ${UI.rule}` }} />
                          }
                        </Box>
                      </Box>
                    )
                  })}
                </Box>
              </Paper>

              {/* 面接の段階（SOCAIAGENT-853） */}
              <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid ${UI.ruleSoft}` }}>
                <Typography id="interview-stage-label" sx={{ fontWeight: 700, fontSize: 17, mb: 0.5 }}>面接の段階</Typography>
                <Typography sx={{ fontSize: 13, color: UI.inkFaint, mb: 1.5 }}>
                  選ぶと、その段階でよく聞かれる内容を重点に練習します。予定に次の面接があれば、その段階を選んであります。
                </Typography>
                {scheduleError && (
                  <Alert
                    severity="warning"
                    role="alert"
                    sx={{ mb: 1.5 }}
                    action={<Button color="inherit" size="small" onClick={onRetrySchedule}>再試行</Button>}
                  >
                    予定を読み込めませんでした。段階は手で選べます。
                  </Alert>
                )}
                <RadioGroup
                  row
                  aria-labelledby="interview-stage-label"
                  value={interviewStage}
                  onChange={(e) => {
                    const next = INTERVIEW_STAGES.find((s) => s.id === e.target.value)?.id ?? ''
                    setInterviewStage(next)
                  }}
                >
                  <FormControlLabel value="" control={<Radio size="small" />} label="指定しない" />
                  {INTERVIEW_STAGES.map((stage) => (
                    <FormControlLabel key={stage.id} value={stage.id} control={<Radio size="small" />} label={stage.label} />
                  ))}
                </RadioGroup>
              </Paper>
            </Box>

            {/* Right: Summary + CTA */}
            <Box sx={{ position: { md: 'sticky' }, top: 32, display: 'flex', flexDirection: 'column', gap: 3 }}>
              <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid color-mix(in srgb, ${UI.mark} 19%, transparent)`, bgcolor: `color-mix(in srgb, ${UI.mark} 2%, transparent)` }}>
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mb: 3 }}>
                  <Box sx={{ width: 48, height: 48, borderRadius: 2, bgcolor: UI.field, border: `1px solid ${UI.ruleSoft}`, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
                    <ApartmentIcon sx={{ color: UI.mark }} />
                  </Box>
                  <Box>
                    <Typography sx={{ fontWeight: 700, fontSize: 15 }}>{interviewCompany?.name || '企業未選択'}</Typography>
                    <Typography sx={{ fontSize: 13, color: UI.inkFaint }}>{interviewCompany?.industry || '業種未設定'}</Typography>
                  </Box>
                </Box>

                <Stack spacing={2.5}>
                  <Box>
                    <Typography sx={{ fontSize: 11, fontWeight: 700, color: UI.inkFaint, textTransform: 'uppercase', letterSpacing: 1, mb: 0.5 }}>応募ポジション</Typography>
                    <Typography sx={{ fontWeight: 600, fontSize: 15 }}>{selectedPosition.title}</Typography>
                  </Box>
                  <Box>
                    <Typography sx={{ fontSize: 11, fontWeight: 700, color: UI.inkFaint, textTransform: 'uppercase', letterSpacing: 1, mb: 0.5 }}>面接の段階</Typography>
                    <Typography sx={{ fontWeight: 600, fontSize: 15 }}>
                      {INTERVIEW_STAGES.find((s) => s.id === interviewStage)?.label ?? '指定しない'}
                    </Typography>
                  </Box>
                  <Box>
                    <Typography sx={{ fontSize: 11, fontWeight: 700, color: UI.inkFaint, textTransform: 'uppercase', letterSpacing: 1, mb: 0.5 }}>企業概要</Typography>
                    <Typography sx={{ fontSize: 13, color: UI.inkFaint, lineHeight: 1.7 }}>
                      {interviewCompany?.description
                        ? interviewCompany.description.slice(0, 120) + (interviewCompany.description.length > 120 ? '...' : '')
                        : '企業を選択すると詳細が表示されます。'}
                    </Typography>
                  </Box>
                  <Box sx={{ pt: 2, borderTop: `1px solid color-mix(in srgb, ${UI.mark} 8%, transparent)` }}>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1 }}>
                      <Typography sx={{ fontSize: 14 }}>⏱</Typography>
                      <Typography sx={{ fontSize: 13, color: UI.inkSoft }}>所要時間: {interviewLimits.maxMinutes}分</Typography>
                    </Box>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                      <Typography sx={{ fontSize: 14 }}>❓</Typography>
                      <Typography sx={{ fontSize: 13, color: UI.inkSoft }}>
                        {selectedPosition.questions}問（1問あたり約{Math.round(questionDurationSeconds / 60)}分）
                      </Typography>
                    </Box>
                  </Box>
                </Stack>
              </Paper>

              {/* 企業別面接傾向ヒント */}
              {interviewCompany && (
                <Paper elevation={0} sx={{ p: 2.5, borderRadius: 2, border: '1px solid', borderColor: colors.hintsBorder, bgcolor: colors.hintsBg }}>
                  <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1.5 }}>
                    <LightbulbIcon sx={{ fontSize: 18, color: colors.hintsIcon }} />
                    <Typography sx={{ fontWeight: 700, fontSize: 14, color: colors.hintsTitle }}>
                      {interviewCompany.name} の面接傾向
                    </Typography>
                  </Box>
                  {hintsLoading ? (
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                      <CircularProgress size={14} sx={{ color: colors.hintsIcon }} />
                      <Typography sx={{ fontSize: 12, color: colors.hintsTitle }}>企業情報を読み込み中...</Typography>
                    </Box>
                  ) : hintsError ? (
                    <Alert
                      severity="error"
                      action={<Button color="inherit" size="small" onClick={onRetryHints}>再試行</Button>}
                    >
                      面接傾向を取得できませんでした。面接は開始できます。{hintsError}
                    </Alert>
                  ) : companyHints && (companyHints.style_tags.length > 0 || companyHints.top_questions.length > 0 || companyHints.company_brief) ? (
                    <Stack spacing={1.5}>
                      {companyHints.company_brief ? (
                        <Box>
                          <Typography sx={{ fontSize: 11, fontWeight: 700, color: colors.hintsLabel, mb: 0.5 }}>企業スナップショット（DB）</Typography>
                          <Typography sx={{ fontSize: 12, color: colors.hintsBody, whiteSpace: 'pre-wrap', lineHeight: 1.5 }}>
                            {companyHints.company_brief}
                          </Typography>
                        </Box>
                      ) : null}
                      {companyHints.style_tags.length > 0 && (
                        <Box>
                          <Typography sx={{ fontSize: 11, fontWeight: 700, color: colors.hintsLabel, mb: 0.5 }}>面接スタイル</Typography>
                          <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 0.5 }}>
                            {withStableKeys(companyHints.style_tags).map(({ key, item: tag }) => (
                              <Chip key={key} label={tag} size="small" sx={{ bgcolor: colors.hintsTag, color: colors.hintsTitle, fontWeight: 600, fontSize: 11, border: '1px solid', borderColor: colors.hintsBorder }} />
                            ))}
                          </Box>
                        </Box>
                      )}
                      {companyHints.top_questions.length > 0 && (
                        <Box>
                          <Typography sx={{ fontSize: 11, fontWeight: 700, color: colors.hintsLabel, mb: 0.5 }}>よく聞かれる質問</Typography>
                          <Stack spacing={0.5}>
                            {withStableKeys(companyHints.top_questions).map(({ key, item: q, index: i }) => (
                              <Box key={key} sx={{ display: 'flex', gap: 1, alignItems: 'flex-start' }}>
                                <Typography sx={{ fontSize: 11, fontWeight: 700, color: UI.mark, minWidth: 16 }}>{i + 1}.</Typography>
                                <Typography sx={{ fontSize: 12, color: colors.hintsBody, lineHeight: 1.5 }}>{q}</Typography>
                              </Box>
                            ))}
                          </Stack>
                        </Box>
                      )}
                    </Stack>
                  ) : (
                    <Typography sx={{ fontSize: 12, color: colors.hintsTitle }}>
                      この企業の面接傾向はまだありません。面接を始めると、管理者に情報の取得を依頼します。
                    </Typography>
                  )}
                </Paper>
              )}

              <Button
                variant="contained"
                fullWidth
                endIcon={<ArrowForwardIcon />}
                // ヒントは付加情報なので、取得を待たずに開始できる（取得できていなければ標準の質問で進む）
                disabled={!interviewCompany}
                onClick={() => { void handleStartInterview() }}
                sx={{
                  bgcolor: UI.mark, '&:hover': { bgcolor: `color-mix(in srgb, ${UI.mark} 88%, transparent)` },
                  borderRadius: 2, py: 1.8, fontWeight: 700, fontSize: 16,
                  textTransform: 'none',
                  boxShadow: `0 8px 24px color-mix(in srgb, ${UI.mark} 19%, transparent)`,
                  '&:disabled': { bgcolor: UI.ruleSoft, color: UI.inkFaint, boxShadow: 'none' },
                }}
              >
                面接を開始する
              </Button>
              <Typography sx={{ fontSize: 12, textAlign: 'center', color: UI.inkFaint }}>
                開始すると利用規約に同意したことになります
              </Typography>
            </Box>
          </Box>
        </Box>
      </Box>
    </Box>
  )
}

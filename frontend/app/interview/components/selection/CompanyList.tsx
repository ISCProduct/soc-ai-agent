import type { ChangeEvent } from 'react'
import { Box, Button, LinearProgress, Paper, Stack, Typography } from '@mui/material'
import CheckCircleIcon from '@mui/icons-material/CheckCircle'
import SearchIcon from '@mui/icons-material/Search'
import WarningAmberIcon from '@mui/icons-material/WarningAmber'
import { focusRingSx, UI } from '@/lib/design/tokens'
import type { WebSearchCompany } from '@/lib/interview/web-search'
import { withStableKeys } from '@/lib/list-keys'
import type { InterviewCompany } from '../../types'
import { activateOnEnterOrSpace, arrowKeyTarget, focusSiblingByRole } from './selectionKeyboard'
import { useStudentTheme } from '@/components/providers/MuiProvider'
import { SELECTION_COLORS } from '../../callTokens'
import type { SelectionScreenProps } from './types'

type Props = Pick<SelectionScreenProps,
  | 'companySourceTab'
  | 'companySearch'
  | 'interviewCompany'
  | 'allCompanies'
  | 'companiesLoading'
  | 'companiesLoadError'
  | 'onRetryCompaniesLoad'
  | 'webSearchResults'
  | 'webSearchLoading'
  | 'webSearchError'
  | 'onRetryWebSearch'
> & {
  onChangeSource: (source: SelectionScreenProps['companySourceTab']) => void
  onChangeSearch: (value: string) => void
  onSelectCompany: (company: InterviewCompany) => void
  onSelectWebCompany: (result: WebSearchCompany) => void
}

export default function CompanyList({
  companySourceTab,
  companySearch,
  interviewCompany,
  allCompanies,
  companiesLoading,
  companiesLoadError,
  onRetryCompaniesLoad,
  webSearchResults,
  webSearchLoading,
  webSearchError,
  onRetryWebSearch,
  onChangeSource,
  onChangeSearch,
  onSelectCompany,
  onSelectWebCompany,
}: Props) {
  const { mode } = useStudentTheme()
  const colors = SELECTION_COLORS[mode]

  return (
    <Paper elevation={0} sx={{ p: 3, borderRadius: 2, border: `1px solid ${UI.ruleSoft}` }}>
      <Typography sx={{ fontWeight: 700, fontSize: 17, mb: 2 }}>志望企業</Typography>

      {/* Source tab toggle */}
      <Box sx={{ display: 'flex', gap: 1, mb: 2 }}>
        <Button
          size="small"
          onClick={() => onChangeSource('db')}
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
          onClick={() => onChangeSource('web')}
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
          onChange={(e: ChangeEvent<HTMLInputElement>) => onChangeSearch(e.target.value)}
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
                    onClick={() => onSelectCompany(c)}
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
                const selectResult = () => onSelectWebCompany(result)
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
  )
}

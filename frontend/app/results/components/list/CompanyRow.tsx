'use client'

import type { MouseEvent } from 'react'
import { Box, Button, IconButton, Tooltip, Typography } from '@mui/material'
import { Favorite, FavoriteBorder } from '@mui/icons-material'
import { visuallyHidden } from '@mui/utils'
import type { Company, PreferenceCheck } from '../../types'
import { focusRingSx, leadSentences, UI } from '@/lib/design/tokens'
import { buildMetaLine, isThinEvidence } from './companyRules'
import { CompanyActions } from './CompanyActions'
import { FitScore } from './FitScore'
import { MatchedAxisLine } from './MatchedAxisLine'
import type { CompanyRowContext } from './rowContext'
import AxisBreakdownPanel from '../AxisBreakdownPanel'

/** 企業1行。箱は作らず、罫線で区切る親（CompanyList）の中に置く。 */
/** nameHeading: 企業名の見出しの階層。段の見出し（h2）の下に並べるときは h3 */
export function CompanyRow({ company, rank, ctx, nameHeading = 'h2' }: { company: Company; rank: number; ctx: CompanyRowContext; nameHeading?: 'h2' | 'h3' }) {
  const { isDesktop } = ctx
  const axesOpen = company.matchId !== undefined && ctx.openAxes.has(company.matchId)
  const thin = isThinEvidence(company, ctx.maxAxisCount, ctx.isProvisional)

  const favorite = (
    <Tooltip title={company.isFavorited ? 'お気に入りから外す' : 'お気に入りに入れる'}>
      <span>
        <IconButton
          onClick={(e: MouseEvent) => ctx.onToggleFavorite(e, company)}
          aria-label={`${company.name}をお気に入りに入れる・外す`}
          aria-pressed={company.isFavorited === true}
          disabled={ctx.favoritingId === company.matchId}
          sx={{ color: company.isFavorited ? UI.flag : UI.inkFaint, width: 44, height: 44 }}
        >
          {company.isFavorited ? <Favorite sx={{ width: 22, height: 22 }} /> : <FavoriteBorder sx={{ width: 22, height: 22 }} />}
        </IconButton>
      </span>
    </Tooltip>
  )

  return (
    <Box
      component="li"
      sx={{ px: { xs: 2.25, md: 3.5 }, pt: { xs: 2.5, md: 3 }, pb: { xs: 2.25, md: 2.75 }, borderTop: `1px solid ${UI.rule}`, '&:first-of-type': { borderTop: 'none' } }}
    >
      <Box sx={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 1.5 }}>
        <Box sx={{ display: 'flex', alignItems: 'flex-start', gap: { xs: 1.5, md: 1.75 }, minWidth: 0 }}>
          <Typography variant="h5" component="p" aria-hidden sx={{ lineHeight: 1.35, fontWeight: 700, color: UI.inkFaint, width: 28, flexShrink: 0, fontVariantNumeric: 'tabular-nums' }}>
            {rank}
          </Typography>
          <Box sx={{ minWidth: 0 }}>
            <Typography variant="h6" component={nameHeading} sx={{ lineHeight: 1.65, fontWeight: 700 }}>
              <Box
                component="button"
                type="button"
                onClick={() => ctx.onSelectCompany(company)}
                sx={{ font: 'inherit', color: UI.ink, textAlign: 'left', cursor: 'pointer', p: 0, border: 0, background: 'none', '&:focus-visible': focusRingSx() }}
              >
                {company.name}
              </Box>
            </Typography>
            <Typography variant="caption" component="p" sx={{ lineHeight: 1.55, color: UI.inkSoft }}>{buildMetaLine(company)}</Typography>
          </Box>
        </Box>
        <Box sx={{ display: 'flex', alignItems: 'center', gap: { xs: 0, md: 1.75 }, flexShrink: 0, mt: { xs: -0.5, md: 0 } }}>
          {favorite}
          {isDesktop && <FitScore score={company.matchScore} />}
        </Box>
      </Box>

      <Box sx={{ pl: { xs: 5, md: 5.25 }, display: 'grid', gap: 1.25, mt: { xs: 0.5, md: 1.25 } }}>
        {!isDesktop && <FitScore score={company.matchScore} />}
        {/* 希望で並べたときは「希望に合う理由」を別の欄に出す（SOCAIAGENT-850）。職種の募集もこの中に入る */}
        {company.preferenceChecks && <PreferenceReasons checks={company.preferenceChecks} />}
        {company.jobMatched && !company.preferenceChecks && (
          <Typography variant="caption" component="p" sx={{ lineHeight: 1.55, color: UI.inkSoft }}>選んだ職種の募集があります。</Typography>
        )}
        {/* 参考の印は文字で出す（色だけで伝えない）。理由は文頭の「参考:」から続けて読める */}
        {company.isReference && company.fitNote && (
          <Typography variant="caption" component="p" sx={{ lineHeight: 1.55, color: UI.flag }}>{company.fitNote}</Typography>
        )}
        <Typography variant="body1" sx={{ lineHeight: { xs: 1.85, md: 1.75 }, color: UI.ink }}>
          {leadSentences(company.description)}
        </Typography>
        {thin && (
          <Typography variant="caption" component="p" sx={{ lineHeight: 1.55, fontWeight: 700, color: UI.flag }}>
            △ 根拠にできた項目が{company.matchedAxisCount}つです（他の候補より少なめ）
          </Typography>
        )}
        {/*
          内訳を開いた行では隠す。一覧の値は推薦を計算した時点のもので、内訳は今のスコアから計算するので、
          推薦のあとに適性検査を受けるなどすると、同じ軸が別の値で並ぶ。
        */}
        {company.preferenceChecks && (
          <Typography variant="subtitle2" component="p" sx={{ lineHeight: 1.55, fontWeight: 700, color: UI.inkSoft }}>志向の近さ</Typography>
        )}
        {!axesOpen && <MatchedAxisLine categoryScores={company.categoryScores} />}
        {/* 軸ごとの内訳（SOCAIAGENT-611）。行全体が企業詳細を開くので、この中のクリック・キー操作は行へ伝えない。 */}
        {company.matchId !== undefined && (
          <Box onClick={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
            <Button
              size="small"
              variant="text"
              aria-expanded={axesOpen}
              aria-controls={`axes-${company.matchId}`}
              onClick={() => ctx.onToggleAxes(company.matchId as number)}
              sx={{ px: 0, minWidth: 0 }}
            >
              {axesOpen ? '軸ごとの内訳を閉じる' : '軸ごとの内訳を見る'}
            </Button>
            {axesOpen && (
              <Box id={`axes-${company.matchId}`}>
                <AxisBreakdownPanel matchId={company.matchId} cache={ctx.axesCache} />
              </Box>
            )}
          </Box>
        )}
        {ctx.onFeedback && company.matchId && (
          <Box role="group" aria-label={`${company.name}の提案への回答`} sx={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 1 }}>
            <Typography variant="caption" component="span" sx={{ color: UI.inkSoft }}>この提案は？</Typography>
            {(['fit', 'unfit'] as const).map((verdict) => (
              <Button
                key={verdict}
                size="small"
                variant={company.feedback === verdict ? 'contained' : 'outlined'}
                aria-pressed={company.feedback === verdict}
                disabled={ctx.feedbackingId === company.matchId}
                onClick={(e) => ctx.onFeedback?.(e, company, verdict)}
                sx={{ minHeight: 44, minWidth: 64 }}
              >
                {verdict === 'fit' ? '合う' : '合わない'}
              </Button>
            ))}
          </Box>
        )}
        <CompanyActions company={company} ctx={ctx} />
      </Box>
    </Box>
  )
}

/** 状態は記号と文で示す（色だけにしない）。読み上げでは記号の代わりに言葉を読む */
const CHECK_MARK: Record<PreferenceCheck['status'], { mark: string; label: string }> = {
  met: { mark: '✓', label: '合う' },
  unknown: { mark: '？', label: '確かめられない' },
  unmet: { mark: '✕', label: '合わない' },
}

/** 「希望に合う理由」。項目ごとに ✓／？／✕ と文 */
function PreferenceReasons({ checks }: { checks: PreferenceCheck[] }) {
  return (
    <Box>
      <Typography variant="subtitle2" component="p" sx={{ lineHeight: 1.55, fontWeight: 700, color: UI.inkSoft }}>希望に合う理由</Typography>
      <Box component="ul" aria-label="希望に合う理由" sx={{ listStyle: 'none', m: 0, p: 0 }}>
        {checks.map((c) => (
          <Box component="li" key={c.item} sx={{ typography: 'body1', display: 'flex', gap: 0.75, lineHeight: 1.5, color: c.status === 'unmet' ? UI.flag : UI.ink }}>
            <Box component="span" aria-hidden sx={{ fontWeight: 700, flexShrink: 0 }}>{CHECK_MARK[c.status].mark}</Box>
            <Box component="span" sx={visuallyHidden}>{CHECK_MARK[c.status].label}: </Box>
            <span>{c.text}</span>
          </Box>
        ))}
      </Box>
    </Box>
  )
}

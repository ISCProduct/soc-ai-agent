'use client'

import { Box, Typography } from '@mui/material'
import type { Company, PreferenceSummary, PreferenceTier } from '../../types'
import { groupByPreferenceTier } from '../../utils'
import { UI } from '@/lib/design/tokens'
import { CompanyRow } from './CompanyRow'
import type { CompanyRowContext } from './rowContext'

/**
 * 段の見出しと補足（SOCAIAGENT-850。Figma 案A）。
 * 件数は出さない（一覧は上位の一部なので、段の全体の社数と誤解される）。
 */
const TIER_HEADINGS: Record<PreferenceTier, { title: string; note?: string }> = {
  3: { title: '希望に合う企業' },
  2: { title: '希望を確かめられない企業', note: '企業側の情報が足りず、希望に合うか確かめられない企業です。' },
  1: {
    title: 'ここから下は希望の条件外',
    note: '希望の条件のどれかに合いませんが、志向が近い企業です。✕ の項目が合わない条件です。',
  },
}

/** 「あなたの希望: 職種 ／ 分野 ／ 勤務地」 */
function preferenceLine(p: PreferenceSummary): string {
  return [p.job, p.industries.join('、'), p.prefectures.join('、')].filter(Boolean).join(' ／ ')
}

function Rows({ companies, start, ctx, nameHeading = 'h2' }: { companies: Company[]; start: number; ctx: CompanyRowContext; nameHeading?: 'h2' | 'h3' }) {
  return (
    <Box component="ol" sx={{ listStyle: 'none', m: 0, p: 0 }}>
      {companies.map((company, i) => (
        <CompanyRow key={`${company.id}-${start + i}`} company={company} rank={start + i + 1} ctx={ctx} nameHeading={nameHeading} />
      ))}
    </Box>
  )
}

/**
 * 罫線で区切った1枚の面。行ごとに箱は作らない。
 * 推薦を希望で並べたときは、段（希望に合う → 確かめられない → 条件外）ごとに見出しで分ける。各段の中は志向の近さの順（API の並び）。
 * 段の無い行は見出しを付けずに並べる（条件外に入れない）。
 */
export function CompanyList({ companies, ctx, preference = null }: { companies: Company[]; ctx: CompanyRowContext; preference?: PreferenceSummary | null }) {
  const groups = preference ? groupByPreferenceTier(companies) : null
  const surface = { border: `1px solid ${UI.rule}`, borderRadius: '8px', backgroundColor: UI.field, overflow: 'hidden' }

  if (!groups || !preference) {
    return (
      <Box component="section" aria-label="あなたに近い企業" sx={surface}>
        {companies.length === 0 ? (
          <Typography variant="body1" sx={{ p: 3, color: UI.inkSoft }}>該当する企業がありません</Typography>
        ) : (
          <Rows companies={companies} start={0} ctx={ctx} />
        )}
      </Box>
    )
  }

  let start = 0
  return (
    <Box component="section" aria-label="あなたに近い企業" sx={{ display: 'grid', gap: 1.5 }}>
      <Box sx={{ ...surface, p: 1.5 }}>
        <Typography variant="body1" sx={{ lineHeight: 1.5, color: UI.ink }}>あなたの希望: {preferenceLine(preference)}</Typography>
        <Typography variant="caption" component="p" sx={{ lineHeight: 1.55, color: UI.inkSoft }}>希望に合う企業を先に並べています。</Typography>
      </Box>
      {groups.map((g, gi) => {
        const heading = g.tier === null ? null : TIER_HEADINGS[g.tier]
        // 見出しの無い組（段の無い行）の企業名は h2。h3 にすると見出しのレベルが飛ぶ
        const rows = <Rows companies={g.companies} start={start} ctx={ctx} nameHeading={heading ? 'h3' : 'h2'} />
        start += g.companies.length
        return (
          <Box key={`${g.tier ?? 'none'}-${gi}`} sx={{ display: 'grid', gap: 1 }}>
            {heading && (
              <Box sx={{ pt: g.tier === 1 ? 1.5 : 0, borderTop: g.tier === 1 ? `2px solid ${UI.rule}` : 'none' }}>
                <Typography variant="h6" component="h2" sx={{ lineHeight: 1.6, fontWeight: 700, color: UI.ink }}>
                  {heading.title}
                </Typography>
                {heading.note && <Typography variant="caption" component="p" sx={{ lineHeight: 1.7, color: UI.inkSoft }}>{heading.note}</Typography>}
              </Box>
            )}
            <Box sx={surface}>{rows}</Box>
          </Box>
        )
      })}
    </Box>
  )
}

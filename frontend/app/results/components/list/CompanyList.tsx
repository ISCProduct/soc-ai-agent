'use client'

import { Box, Typography } from '@mui/material'
import type { Company, PreferenceSummary, PreferenceTier } from '../../types'
import { groupByPreferenceTier } from '../../utils'
import { UI } from '@/lib/design/tokens'
import { CompanyRow } from './CompanyRow'
import type { CompanyRowContext } from './rowContext'

/** 段の見出しと補足（SOCAIAGENT-850。Figma 案A） */
const TIER_HEADINGS: Record<PreferenceTier, { title: (n: number) => string; note?: string }> = {
  3: { title: (n) => `希望に合う企業（${n} 社）` },
  2: { title: (n) => `希望を確かめられない企業（${n} 社）`, note: '企業側の情報が足りず、希望に合うか確かめられない企業です。' },
  1: {
    title: (n) => `ここから下は希望の条件外（${n} 社）`,
    note: '希望の条件のどれかに合いませんが、志向が近い企業です。✕ の項目が合わない条件です。',
  },
}

/** 「あなたの希望: 職種 ／ 分野 ／ 勤務地」 */
function preferenceLine(p: PreferenceSummary): string {
  return [p.job, p.industries.join('、'), p.prefectures.join('、')].filter(Boolean).join(' ／ ')
}

function Rows({ companies, start, ctx }: { companies: Company[]; start: number; ctx: CompanyRowContext }) {
  return (
    <Box component="ol" sx={{ listStyle: 'none', m: 0, p: 0 }}>
      {companies.map((company, i) => (
        <CompanyRow key={`${company.id}-${start + i}`} company={company} rank={start + i + 1} ctx={ctx} />
      ))}
    </Box>
  )
}

/**
 * 罫線で区切った1枚の面。行ごとに箱は作らない。
 * 推薦を希望で並べたときは、段（希望に合う → 確かめられない → 条件外）ごとに見出しで分ける。各段の中は志向の近さの順（API の並び）。
 */
export function CompanyList({ companies, ctx, preference = null }: { companies: Company[]; ctx: CompanyRowContext; preference?: PreferenceSummary | null }) {
  const groups = preference ? groupByPreferenceTier(companies) : null
  const surface = { border: `1px solid ${UI.rule}`, borderRadius: '8px', backgroundColor: UI.field, overflow: 'hidden' }

  if (!groups || !preference) {
    return (
      <Box component="section" aria-label="あなたに近い企業" sx={surface}>
        {companies.length === 0 ? (
          <Typography sx={{ p: 3, fontSize: 14, color: UI.inkSoft }}>該当する企業がありません</Typography>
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
        <Typography sx={{ fontSize: 15, lineHeight: '24px', color: UI.ink }}>あなたの希望: {preferenceLine(preference)}</Typography>
        <Typography sx={{ fontSize: 13, lineHeight: '22px', color: UI.inkSoft }}>希望に合う企業を先に並べています。</Typography>
      </Box>
      {groups.map((g) => {
        const heading = TIER_HEADINGS[g.tier]
        const rows = <Rows companies={g.companies} start={start} ctx={ctx} />
        start += g.companies.length
        return (
          <Box key={g.tier} sx={{ display: 'grid', gap: 1 }}>
            <Box sx={{ pt: g.tier === 1 ? 1.5 : 0, borderTop: g.tier === 1 ? `2px solid ${UI.rule}` : 'none' }}>
              <Typography component="h2" sx={{ fontSize: 18, lineHeight: '29px', fontWeight: 700, color: UI.ink }}>
                {heading.title(g.companies.length)}
              </Typography>
              {heading.note && <Typography sx={{ fontSize: 14, lineHeight: '24px', color: UI.inkSoft }}>{heading.note}</Typography>}
            </Box>
            <Box sx={surface}>{rows}</Box>
          </Box>
        )
      })}
    </Box>
  )
}

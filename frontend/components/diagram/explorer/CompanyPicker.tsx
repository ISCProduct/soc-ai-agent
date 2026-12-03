'use client'

import { useEffect, useMemo, useState } from 'react'
import { Box, Button, ButtonBase, InputAdornment, TextField, Typography } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import ArrowForward from '@mui/icons-material/ArrowForward'
import Search from '@mui/icons-material/Search'
import { PageLoading } from '@/components/common/PageLoading'
import { fetchCompanyRelations, type CapitalRelation, type Company } from '@/lib/company/data'
import { CONTENT_MAX_WIDTH, UI } from '@/lib/design/tokens'

type PickerCompany = Pick<Company, 'id' | 'name' | 'name_reading'> & {
  neighbors: Set<number>
  parentIds: Set<number>
  hasChildren: boolean
  capital: boolean
}

function CompanyPickerRow({ company, onSelect, parentName, nested = false }: {
  company: PickerCompany
  onSelect: (id: number, mode: 'capital' | 'business') => void
  parentName?: string
  nested?: boolean
}) {
  return <ButtonBase onClick={() => onSelect(company.id, company.capital ? 'capital' : 'business')}
    sx={{
      width: '100%', px: { xs: 2.25, sm: 2.5 }, py: { xs: nested ? 1.5 : 2.25, sm: nested ? 1.25 : 1.75 }, minHeight: 56,
      textAlign: 'left', justifyContent: 'space-between', gap: 2, borderRadius: '10px',
      '&:hover': { bgcolor: UI.paper }, '&.Mui-focusVisible': { outline: `2px solid ${UI.mark}`, outlineOffset: -2 },
    }}>
    <Box component="span" sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>
      <Typography component="span" sx={{ display: 'block', fontWeight: 700, fontSize: nested ? 15 : 17, lineHeight: 1.4 }}>{company.name}</Typography>
      {parentName && <Typography component="span" sx={{ display: 'block', mt: 0.25, fontSize: 13, color: UI.inkSoft }}>親会社：{parentName}</Typography>}
      <Typography component="span" sx={{ display: 'block', mt: { xs: 0.75, sm: 0.5 }, fontSize: 13, lineHeight: 1.5, color: UI.inkSoft }}>つながりのある企業：{company.neighbors.size}社</Typography>
    </Box>
    <ArrowForward aria-hidden sx={{ flexShrink: 0, fontSize: nested ? 18 : 20, color: UI.mark }} />
  </ButtonBase>
}

function normalizeCompanyName(value: string) {
  return value.normalize('NFKC').toLocaleLowerCase('ja').replace(/\s/g, '')
    // 対応するひらがなはカタカナのコードポイントより 0x60 小さい。
    .replace(/[ァ-ヶヽヾ]/g, (kana) => String.fromCharCode(kana.charCodeAt(0) - 0x60))
}

export function CompanyPicker({ onSelect }: { onSelect: (id: number, mode: 'capital' | 'business') => void }) {
  const [relations, setRelations] = useState<CapitalRelation[] | null>(null)
  const [error, setError] = useState(false)
  const [retry, setRetry] = useState(0)
  const [query, setQuery] = useState('')
  useEffect(() => {
    let active = true
    setError(false)
    fetchCompanyRelations().then((data) => { if (active) setRelations(data) }).catch(() => { if (active) setError(true) })
    return () => { active = false }
  }, [retry])
  const { companies, byId, childrenByParent, groupedIds } = useMemo(() => {
    const byId = new Map<number, PickerCompany>()
    for (const relation of relations ?? []) {
      for (const [a, b] of [[relation.parent, relation.child], [relation.from, relation.to]]) {
        if (!a || !b || a.id === b.id) continue
        for (const [company, other] of [[a, b], [b, a]]) {
          const entry = byId.get(company.id) ?? {
            id: company.id, name: company.name, name_reading: company.name_reading,
            neighbors: new Set<number>(), parentIds: new Set<number>(), hasChildren: false, capital: false,
          }
          entry.neighbors.add(other.id)
          entry.capital ||= relation.relation_type.startsWith('capital')
          byId.set(company.id, entry)
        }
      }
      if (relation.relation_type === 'capital_subsidiary' && relation.parent && relation.child && relation.parent.id !== relation.child.id) {
        byId.get(relation.parent.id)!.hasChildren = true
        byId.get(relation.child.id)!.parentIds.add(relation.parent.id)
      }
    }
    const companies = [...byId.values()].sort((a, b) => a.name.localeCompare(b.name, 'ja') || a.id - b.id)
    const childrenByParent = new Map<number, PickerCompany[]>()
    const groupedIds = new Set<number>()
    for (const company of companies) {
      // 親が複数の会社は単独表示とし、親会社の行は一覧から直接選べるようにする。
      if (company.parentIds.size !== 1 || company.hasChildren) continue
      const parentId = company.parentIds.values().next().value!
      const siblings = childrenByParent.get(parentId) ?? []
      siblings.push(company)
      childrenByParent.set(parentId, siblings)
      groupedIds.add(company.id)
    }
    return { companies, byId, childrenByParent, groupedIds }
  }, [relations])
  const keyword = normalizeCompanyName(query)
  const visible = keyword ? companies.filter((company) =>
    normalizeCompanyName(company.name).includes(keyword)
    || normalizeCompanyName(company.name_reading ?? '').includes(keyword),
  ) : companies
  const rows = keyword ? visible : visible.filter((company) => !groupedIds.has(company.id))
  return <Box component="section" aria-labelledby="company-picker-title" sx={{ width: '100%', maxWidth: CONTENT_MAX_WIDTH, mx: 'auto', flexShrink: 0, pb: 3 }}>
    <Box sx={{
      display: 'grid', gridTemplateColumns: { xs: 'minmax(0, 1fr)', md: 'minmax(0, 1fr) minmax(260px, 42%)' },
      alignItems: 'center', gap: { xs: 2, sm: 1.5, md: 3 }, p: { xs: 2.5, sm: 2, md: 2.5 }, mb: { xs: 2.5, sm: 2 },
      bgcolor: UI.markTint, border: `1px solid ${UI.rule}`, borderInlineStart: `3px solid ${UI.mark}`, borderRadius: '12px',
    }}>
      <Box>
        <Typography id="company-picker-title" component="h2" sx={{ fontSize: { xs: 18, md: 20 }, fontWeight: 700, mb: 0.25 }}>気になる企業から探す</Typography>
        <Typography sx={{ fontSize: 14, color: UI.inkSoft }}>親会社の下を開くと、子会社も選べます。</Typography>
      </Box>
      <TextField fullWidth size="small" label="企業名で検索" value={query} onChange={(event) => setQuery(event.target.value)}
        slotProps={{ input: { startAdornment: <InputAdornment position="start"><Search aria-hidden fontSize="small" /></InputAdornment> } }}
        sx={{ '& .MuiOutlinedInput-root': { minHeight: { xs: 48, sm: 44 }, bgcolor: UI.field, borderRadius: '8px' } }} />
    </Box>
    {error ? <Alert severity="error" action={<Button onClick={() => setRetry((value) => value + 1)}>再試行</Button>}>企業一覧を取得できませんでした。</Alert>
      : !relations ? <PageLoading message="企業一覧を読み込んでいます…" />
        : <>
          <Typography role="status" sx={{ mb: { xs: 2, sm: 1.5 }, fontSize: 14, fontWeight: 700, color: UI.inkSoft }}>{visible.length}社</Typography>
          {visible.length === 0 && <Typography>{companies.length === 0 ? '相関図を表示できる企業はまだ登録されていません。' : '条件に合う企業が見つかりません。企業名を変えて検索してください。'}</Typography>}
          <Box component="ul" role="list" sx={{
            display: 'grid', gridTemplateColumns: { xs: 'minmax(0, 1fr)', lg: rows.length > 1 ? 'repeat(2, minmax(0, 1fr))' : 'minmax(0, 1fr)' },
            alignItems: 'start', rowGap: { xs: 2, sm: 1.5, lg: 2 }, columnGap: 2.5, listStyle: 'none', m: 0, p: 0,
          }}>
            {rows.map((company) => {
              const children = !keyword ? childrenByParent.get(company.id) : undefined
              const parentId = company.parentIds.size === 1 ? company.parentIds.values().next().value : undefined
              const parentName = keyword && parentId !== undefined ? byId.get(parentId)?.name : undefined
              return <Box component="li" key={company.id} sx={{ minWidth: 0, bgcolor: UI.field, border: `1px solid ${UI.rule}`, borderRadius: '12px' }}>
                <CompanyPickerRow company={company} onSelect={onSelect} parentName={parentName} />
                {children && <Box component="details" sx={{ borderTop: `1px solid ${UI.rule}` }}>
                  <Box component="summary" aria-label={`${company.name}の子会社${children.length}社`} sx={{
                    px: { xs: 2.25, sm: 2.5 }, py: { xs: 1.75, sm: 1.5 }, minHeight: { xs: 48, sm: 44 },
                    boxSizing: 'border-box', cursor: 'pointer',
                    bgcolor: UI.markTint, color: UI.mark, fontSize: 14, fontWeight: 600, lineHeight: '20px', borderRadius: '0 0 11px 11px',
                    '&:hover': { bgcolor: UI.paper }, '&:focus-visible': { outline: `2px solid ${UI.mark}`, outlineOffset: -2 },
                  }}>子会社{children.length}社</Box>
                  <Box component="ul" sx={{ listStyle: 'none', m: 0, pb: 1, pl: { xs: 2, sm: 2.5 }, pr: 1.5,
                    '& > li': { borderLeft: `2px solid ${UI.rule}` },
                  }}>
                    {children.map((child) => <li key={child.id}><CompanyPickerRow company={child} onSelect={onSelect} nested /></li>)}
                  </Box>
                </Box>}
              </Box>
            })}
          </Box>
        </>}
  </Box>
}

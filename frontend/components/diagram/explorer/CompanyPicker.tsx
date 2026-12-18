'use client'

import { ErrorState } from '@/components/common/ErrorState'
import { useEffect, useState } from 'react'
import { Box, Button, ButtonBase, TextField, Typography } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import ArrowForward from '@mui/icons-material/ArrowForward'
import { PageLoading } from '@/components/common/PageLoading'
import { fetchCompanyRelations } from '@/lib/company/data'
import { UI } from '@/lib/design/tokens'

type CompanyOption = { id: number; name: string; industry?: string }

const PAGE_SIZE = 50
// 起点候補 API が読み飛ばせる件数の上限（Backend の publicListMaxOffset と同じ値）。
// これより先のページは API が 400 を返すので、押せない「次へ」にして企業名での絞り込みを案内する。
export const CORRELATION_OPTIONS_MAX_OFFSET = 10000

export function CompanyPicker({ onSelect }: { onSelect: (id: number, mode: 'capital' | 'business') => void }) {
  const [companies, setCompanies] = useState<CompanyOption[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [retry, setRetry] = useState(0)
  const [query, setQuery] = useState('')
  const [offset, setOffset] = useState(0)
  const [businessOnlyIds, setBusinessOnlyIds] = useState<Set<number>>(new Set())
  const [relationWarning, setRelationWarning] = useState(false)
  useEffect(() => {
    let active = true
    fetchCompanyRelations().then((relations) => {
      const typesByCompany = new Map<number, { hasRelation: boolean; hasCapital: boolean }>()
      for (const relation of relations) {
        const ids = [relation.parent?.id, relation.child?.id, relation.from?.id, relation.to?.id].filter((id): id is number => typeof id === 'number')
        for (const id of ids) {
          const types = typesByCompany.get(id) ?? { hasRelation: false, hasCapital: false }
          types.hasRelation = true
          types.hasCapital ||= relation.relation_type.startsWith('capital')
          typesByCompany.set(id, types)
        }
      }
      if (active) setBusinessOnlyIds(new Set([...typesByCompany].filter(([, types]) => types.hasRelation && !types.hasCapital).map(([id]) => id)))
    }).catch(() => { if (active) setRelationWarning(true) })
    return () => { active = false }
  }, [])
  useEffect(() => {
    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      setLoading(true)
      setError(false)
      const params = new URLSearchParams({ limit: String(PAGE_SIZE), offset: String(offset) })
      if (query.trim()) params.set('name', query.trim())
      fetch(`/api/companies/correlation-options?${params}`, { cache: 'no-store', signal: controller.signal })
        .then(async (response) => {
          if (!response.ok) throw new Error('企業一覧を取得できませんでした')
          const body: unknown = await response.json()
          if (!body || typeof body !== 'object' || !('companies' in body) || !Array.isArray(body.companies) || !('total' in body) || typeof body.total !== 'number') {
            throw new Error('企業一覧の形式が不正です')
          }
          const options = body.companies.filter((item): item is CompanyOption =>
            typeof item === 'object' && item !== null && 'id' in item && typeof item.id === 'number' && 'name' in item && typeof item.name === 'string' && (!('industry' in item) || typeof item.industry === 'string'),
          )
          if (!controller.signal.aborted) {
            setCompanies(options)
            setTotal(body.total)
          }
        })
        .catch(() => { if (!controller.signal.aborted) setError(true) })
        .finally(() => { if (!controller.signal.aborted) setLoading(false) })
    }, query ? 250 : 0)
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [query, offset, retry])
  // ページ送りで届く件数（上限の先は表示しない）
  const reachable = Math.min(total, CORRELATION_OPTIONS_MAX_OFFSET + PAGE_SIZE)
  const nextOffset = offset + PAGE_SIZE
  const atOffsetLimit = nextOffset < total && nextOffset > CORRELATION_OPTIONS_MAX_OFFSET
  return <Box component="section" aria-labelledby="company-picker-title" sx={{ width: '100%', maxWidth: 760, mx: 'auto', mt: { xs: 2, md: 4 }, minHeight: 0, overflowY: 'auto', pb: 3, px: 0.5 }}>
    <Typography id="company-picker-title" component="h2" sx={{ fontSize: 22, fontWeight: 700, mb: 2 }}>気になる企業から探す</Typography>
    <Typography sx={{ mb: 3 }}>企業を選ぶと、登録済みのつながりを確認できます。関係データが未登録の企業も起点として開けます。</Typography>
    <TextField fullWidth label="企業名で検索" value={query} onChange={(event) => { setLoading(true); setError(false); setQuery(event.target.value); setOffset(0) }} sx={{ mb: 2, '& .MuiOutlinedInput-root': { borderRadius: '12px' } }} />
    {error ? <ErrorState title="企業一覧を取得できませんでした。" onRetry={() => setRetry((value) => value + 1)} retryLabel="再試行" />
      : loading ? <PageLoading message="企業一覧を読み込んでいます…" />
        : <>
          <Typography role="status" sx={{ mb: 3 }}>{query ? `${total}社が見つかりました` : `${total.toLocaleString()}社から検索できます`}</Typography>
          {relationWarning && <Alert severity="warning">関係情報を取得できなかったため、企業を開くと資本関係から表示します。</Alert>}
          {companies.length === 0 && <Typography>条件に合う企業が見つかりません。企業名を変えて検索してください。</Typography>}
          <Box sx={{ display: 'grid', gap: 1.5 }}>
            {companies.map((company) => <ButtonBase key={company.id} onClick={() => onSelect(company.id, businessOnlyIds.has(company.id) ? 'business' : 'capital')}
              sx={{ p: 2.5, minHeight: 96, border: `1px solid ${UI.rule}`, borderRadius: '12px', textAlign: 'left', justifyContent: 'space-between', gap: 2, '&:hover': { bgcolor: UI.paper }, '&.Mui-focusVisible': { outline: `2px solid ${UI.mark}`, outlineOffset: 2 } }}>
              <Box sx={{ minWidth: 0, overflowWrap: 'anywhere' }}><Typography component="span" sx={{ display: 'block', fontWeight: 700, fontSize: 18 }}>{company.name}</Typography>{company.industry && <Typography component="span" sx={{ display: 'block', mt: 0.5, fontSize: 14, color: UI.inkSoft }}>{company.industry}</Typography>}</Box>
              <ArrowForward aria-hidden sx={{ flexShrink: 0 }} />
            </ButtonBase>)}
          </Box>
          {(total > PAGE_SIZE || offset > 0) && <Box sx={{ display: 'flex', justifyContent: 'center', alignItems: 'center', gap: 2, mt: 2 }}>
            <Button disabled={offset === 0} onClick={() => setOffset((value) => Math.max(0, value - PAGE_SIZE))}>前へ</Button>
            <Typography>{Math.floor(offset / PAGE_SIZE) + 1} / {Math.ceil(reachable / PAGE_SIZE)}</Typography>
            <Button disabled={nextOffset >= total || atOffsetLimit} onClick={() => setOffset((value) => value + PAGE_SIZE)}>次へ</Button>
          </Box>}
          {atOffsetLimit && <Typography role="note" sx={{ mt: 1, textAlign: 'center', color: UI.inkSoft }}>ここから先の企業は、企業名で絞り込んで探してください。</Typography>}
        </>}
  </Box>
}

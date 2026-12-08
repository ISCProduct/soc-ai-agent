'use client'

import { useCallback, useEffect, useState } from 'react'
import Link from 'next/link'
import { Alert, Box, Button, Card, CardContent, Skeleton, Stack, Typography } from '@mui/material'
import { authService } from '@/lib/auth'
import { getAdminSchoolAccess } from '@/lib/admin/school-access'
import { alertActionBelowOnXsSx } from '@/components/admin/StudentsNeedingAttention'
import type { FunnelResponse, FunnelStage } from '@/components/admin/ConversionFunnelCard'

type Tile = { key: string; label: string; count: number }

type State =
  | { kind: 'loading' }
  | { kind: 'error' }
  | { kind: 'empty' }
  | { kind: 'ready'; tiles: Tile[] }

const TILE_STAGES: { stage: FunnelStage['stage']; label: string }[] = [
  { stage: 'applied', label: '応募した学生' },
  { stage: 'offered', label: '内定がある学生' },
]

async function loadTiles(): Promise<Tile[] | null> {
  const access = await getAdminSchoolAccess()
  // ponytail: 担当校が複数ある教員は先頭校だけを数える（StudentsNeedingAttention と同じ）。
  const school = access.restricted ? access.schools[0]?.id : undefined
  if (access.restricted && school === undefined) return null
  const qs = school !== undefined ? `?school_id=${school}` : ''
  const res = await fetch(`/api/admin/dashboard/funnel${qs}`, {
    headers: authService.getAdminFetchHeaders(),
    cache: 'no-store',
  })
  if (!res.ok) throw new Error('job hunting status fetch failed')
  const body: Partial<FunnelResponse> = await res.json()
  const funnel = body.funnel
  if (!funnel) throw new Error('job hunting status fetch failed')
  if (funnel.students === 0) return null
  const reached = (stage: FunnelStage['stage']) => funnel.stages.find((s) => s.stage === stage)?.reached ?? 0
  return [
    { key: 'students', label: '担当の学生', count: funnel.students },
    ...TILE_STAGES.map((t) => ({ key: t.stage, label: t.label, count: reached(t.stage) })),
  ]
}

/**
 * 教員の入口の先頭に出す「就活状況」（SOCAIAGENT-679）。
 * 担当の学生数・応募した学生・内定がある学生を人数で出し、詳しい段階はダッシュボードのファネルへ送る。
 */
export function JobHuntingStatusSummary() {
  const [state, setState] = useState<State>({ kind: 'loading' })

  const load = useCallback((isStale: () => boolean = () => false) => {
    setState({ kind: 'loading' })
    loadTiles()
      .then((tiles) => { if (!isStale()) setState(tiles ? { kind: 'ready', tiles } : { kind: 'empty' }) })
      .catch(() => { if (!isStale()) setState({ kind: 'error' }) })
  }, [])

  useEffect(() => {
    let stale = false
    load(() => stale)
    return () => { stale = true }
  }, [load])

  return (
    <Box component="section" aria-labelledby="job-hunting-status-heading" sx={{ mb: 3 }}>
      <Typography id="job-hunting-status-heading" variant="h6" component="h2" sx={{ mt: 1, mb: 1.5 }}>
        就活状況
      </Typography>
      <Card elevation={0} sx={{ border: '1px solid', borderColor: 'divider', borderRadius: 1 }}>
        <CardContent>
          {state.kind === 'loading' ? (
            <Stack direction="row" spacing={2} role="status" aria-label="就活状況を読み込み中">
              {[0, 1, 2].map((i) => <Skeleton key={i} variant="rounded" height={64} sx={{ flex: 1 }} />)}
            </Stack>
          ) : state.kind === 'error' ? (
            <Alert
              severity="error"
              sx={alertActionBelowOnXsSx}
              action={<Button color="inherit" onClick={() => load()}>再読み込み</Button>}
            >
              就活状況を読み込めませんでした。時間をおいて再読み込みしてください。
            </Alert>
          ) : state.kind === 'empty' ? (
            <Typography variant="body2" color="text.secondary">
              担当の学生がまだいません。学生が学校のアカウントで登録すると、ここに人数が出ます。
            </Typography>
          ) : (
            <Stack
              component="dl"
              direction={{ xs: 'column', sm: 'row' }}
              spacing={{ xs: 1.5, sm: 3 }}
              sx={{ m: 0 }}
            >
              {state.tiles.map((t) => (
                <Box key={t.key} sx={{ flex: 1, minWidth: 0 }}>
                  <Typography component="dt" variant="body2" color="text.secondary">{t.label}</Typography>
                  <Typography component="dd" variant="h5" sx={{ m: 0 }}>{`${t.count}人`}</Typography>
                </Box>
              ))}
            </Stack>
          )}
          <Stack
            direction={{ xs: 'column', sm: 'row' }}
            spacing={1}
            sx={{ mt: 2, alignItems: { sm: 'center' }, justifyContent: 'space-between' }}
          >
            <Typography variant="caption" color="text.secondary" component="p">
              辞退した選考は内定に数えません。段階ごとの人数はダッシュボードで確認できます。
            </Typography>
            <Button variant="outlined" component={Link} href="/admin/dashboard" sx={{ flexShrink: 0 }}>
              ダッシュボードで詳しく見る
            </Button>
          </Stack>
        </CardContent>
      </Card>
    </Box>
  )
}

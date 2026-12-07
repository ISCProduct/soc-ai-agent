'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import Link from 'next/link'
import { Alert, Box, Button, Chip, Paper, Skeleton, Stack, Typography } from '@mui/material'
import { formatDateTime } from '@/lib/i18n/format'

/**
 * 面接練習で面接傾向を出せなかった企業の一覧。
 *
 * 企業DBの情報もキャッシュも無い企業は、学生の画面に面接傾向が出ない。ここに並べて、
 * 管理者が企業情報を取りに行けるようにする（企業DBにある企業は情報取得ページへ飛べる）。
 * システム管理者専用の API なので、それ以外（403）のときはカードごと出さない。
 */

export type InterviewHintGap = {
  id: number
  company_name: string
  company_id: number | null
  position: string
  miss_count: number
  last_seen_at: string
}

type Props = {
  adminEmail: string
}

/** API が一度に返す最大件数（Backend の hintGapListLimit と同じ）。 */
const LIST_LIMIT = 100

export function InterviewHintGapsCard({ adminEmail }: Props) {
  const [gaps, setGaps] = useState<InterviewHintGap[] | null>(null)
  const [hidden, setHidden] = useState(false)
  const [error, setError] = useState('')
  const [resolvingId, setResolvingId] = useState<number | null>(null)
  // 対応済みにする前に始まった読み込みの結果で、消した行を戻さないよう、最新の世代だけ反映する
  const generation = useRef(0)

  const load = useCallback(async () => {
    if (!adminEmail) return
    const gen = ++generation.current
    setError('')
    try {
      const res = await fetch('/api/admin/interview-hint-gaps', { headers: { 'X-Admin-Email': adminEmail } })
      if (gen !== generation.current) return
      if (res.status === 401 || res.status === 403) {
        // 管理者トークンの期限切れも 403 で返る（本文で見分ける）。それ以外の 403 は権限不足なのでカードを出さない
        const body = (await res.json().catch(() => ({}))) as { message?: unknown; error?: unknown }
        const message = String(body.message ?? body.error ?? '')
        if (gen !== generation.current) return
        if (res.status === 401 || message.includes('有効期限')) {
          setError('ログインの有効期限が切れています。再ログインしてください。')
        } else {
          setHidden(true)
        }
        return
      }
      if (!res.ok) throw new Error(String(res.status))
      const body = (await res.json()) as { gaps?: InterviewHintGap[] }
      if (gen !== generation.current) return
      setGaps(body.gaps ?? [])
    } catch {
      setError('一覧を読み込めませんでした。時間をおいて再読み込みしてください。')
    }
  }, [adminEmail])

  useEffect(() => { void load() }, [load])

  const resolve = async (gap: InterviewHintGap) => {
    setResolvingId(gap.id)
    setError('')
    try {
      const res = await fetch(`/api/admin/interview-hint-gaps/${encodeURIComponent(gap.id)}/resolve`, {
        method: 'PATCH',
        headers: { 'X-Admin-Email': adminEmail },
      })
      if (!res.ok && res.status !== 404) throw new Error(String(res.status))
      generation.current++
      setGaps((prev) => (prev ?? []).filter((g) => g.id !== gap.id))
    } catch {
      setError(`「${gap.company_name}」を対応済みにできませんでした。もう一度お試しください。`)
    } finally {
      setResolvingId(null)
    }
  }

  if (hidden) return null

  return (
    <Paper
      elevation={0}
      component="section"
      aria-labelledby="interview-hint-gaps-title"
      sx={{ border: '1px solid', borderColor: 'divider', borderRadius: 1, p: 2, mb: 2 }}
    >
      <Stack direction="row" alignItems="center" spacing={1} sx={{ mb: 0.5 }}>
        <Typography id="interview-hint-gaps-title" component="h2" sx={{ fontWeight: 700, fontSize: 16 }}>
          面接傾向の情報が無い企業
        </Typography>
        {gaps && gaps.length > 0 && (
          <Chip label={gaps.length >= LIST_LIMIT ? `上位${LIST_LIMIT}件` : `${gaps.length}件`} size="small" color="warning" />
        )}
      </Stack>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>
        学生が面接傾向の無いまま面接練習を始めた企業です（回数の多い順）。企業情報を取得すると、次から表示されます。
      </Typography>

      {error && (
        <Alert severity="error" sx={{ mb: 1.5 }} action={<Button color="inherit" size="small" onClick={() => void load()}>再読み込み</Button>}>
          {error}
        </Alert>
      )}

      {gaps === null && !error ? (
        <Stack spacing={1}>
          <Skeleton height={40} />
          <Skeleton height={40} />
        </Stack>
      ) : gaps && gaps.length === 0 ? (
        <Typography variant="body2" color="text.secondary">対応が必要な企業はありません。</Typography>
      ) : (
        <Stack component="ul" spacing={1} sx={{ listStyle: 'none', p: 0, m: 0 }}>
          {(gaps ?? []).map((gap) => (
            <Box
              component="li"
              key={gap.id}
              sx={{
                display: 'flex',
                flexDirection: { xs: 'column', sm: 'row' },
                alignItems: { xs: 'stretch', sm: 'center' },
                gap: 1,
                p: 1.5,
                border: '1px solid',
                borderColor: 'divider',
                borderRadius: 1,
              }}
            >
              <Box sx={{ flex: 1, minWidth: 0 }}>
                <Typography sx={{ fontWeight: 600, wordBreak: 'break-all' }}>{gap.company_name}</Typography>
                <Typography variant="caption" color="text.secondary">
                  {gap.position ? `${gap.position}・` : ''}{gap.miss_count}回・最後 {formatDateTime(gap.last_seen_at)}
                  {gap.company_id === null ? '・企業DBに未登録' : ''}
                </Typography>
              </Box>
              <Stack direction="row" spacing={1} sx={{ flexShrink: 0 }}>
                {gap.company_id !== null ? (
                  <Button component={Link} href={`/admin/companies/${gap.company_id}/info`} variant="contained" size="small">
                    企業情報を取得
                  </Button>
                ) : (
                  <Button component={Link} href="/admin/companies" variant="outlined" size="small">
                    企業を登録
                  </Button>
                )}
                <Button
                  size="small"
                  onClick={() => void resolve(gap)}
                  disabled={resolvingId === gap.id}
                  aria-label={`${gap.company_name}を対応済みにする`}
                >
                  対応済み
                </Button>
              </Stack>
            </Box>
          ))}
        </Stack>
      )}
    </Paper>
  )
}

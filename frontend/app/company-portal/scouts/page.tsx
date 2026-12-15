'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { formatDateTime } from '@/lib/i18n/format'
import { useRouter } from 'next/navigation'
import { Alert, Box, Button, Link, Paper, Stack, Typography } from '@mui/material'
import { MarkLabel } from '@/components/company-portal/MarkLabel'
import { scoutMark } from '@/lib/company/marks'
import { PageContainer } from '@/components/admin/PageContainer'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { companyAuthService } from '@/lib/company/auth'
import { companyScoutService, type CompanyScout } from '@/lib/company/scouts'

const PAGE_SIZE = 30

function formatWhen(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '—'
  return formatDateTime(d)
}

export default function CompanyPortalScoutsPage() {
  const router = useRouter()
  const [loading, setLoading] = useState(true)
  const [items, setItems] = useState<CompanyScout[]>([])
  const [total, setTotal] = useState(0)
  const [offset, setOffset] = useState(0)
  const [error, setError] = useState('')
  const loadSeq = useRef(0)

  const load = useCallback(async (nextOffset: number) => {
    const seq = ++loadSeq.current
    try {
      const res = await companyScoutService.listScouts({ limit: PAGE_SIZE, offset: nextOffset })
      if (seq !== loadSeq.current) return
      setItems(res.items)
      setTotal(res.total)
      setError('')
    } catch (e) {
      if (seq !== loadSeq.current) return
      setError(e instanceof Error ? e.message : '送信履歴を取得できませんでした')
    }
  }, [])

  useEffect(() => {
    if (!companyAuthService.getStoredUser()) {
      router.replace('/company-portal/sign-in')
      return
    }
    load(0).finally(() => setLoading(false))
  }, [router, load])

  if (loading) {
    return (
      <PageContainer maxWidth={800}>
        <Typography variant="h4" component="h1" fontWeight="bold" sx={{ mb: 3 }}>
          スカウト
        </Typography>
        <ListSkeleton rows={3} label="送信履歴を読み込み中" />
      </PageContainer>
    )
  }

  return (
    <PageContainer maxWidth={800}>
      <Stack
        direction="row"
        alignItems="center"
        justifyContent="space-between"
        flexWrap="wrap"
        useFlexGap
        spacing={1}
        sx={{ mb: 1 }}
      >
        <Typography variant="h4" component="h1" fontWeight="bold">
          スカウト
        </Typography>
        <Button variant="outlined" onClick={() => router.push('/company-portal/scout-templates')}>
          テンプレートを編集
        </Button>
      </Stack>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 3 }}>
        自社から送ったスカウトの状態を確認できます。承諾時に学生が同意した場合だけ、連絡先メールが表示されます。
      </Typography>

      {error && (
        <Alert severity="error" sx={{ mb: 2 }} action={<Button onClick={() => void load(offset)}>再読み込み</Button>}>
          {error}
        </Alert>
      )}

      {items.length === 0 && total === 0 ? (
        <Paper variant="outlined">
          <EmptyState
            title="まだ送信したスカウトはありません"
            description="学生詳細の「スカウトする」から送れます。"
            titleComponent="h2"
            action={
              <Button variant="contained" onClick={() => router.push('/company-portal/students')}>
                学生を探す
              </Button>
            }
          />
        </Paper>
      ) : (
        <Stack spacing={1.5}>
          {items.map((s) => (
            <Paper key={s.id} variant="outlined" sx={{ p: 2 }}>
              <Stack direction="row" justifyContent="space-between" alignItems="flex-start" gap={1} flexWrap="wrap">
                <Typography fontWeight="bold">
                  {s.status === 'accepted' && s.student_name ? `${s.student_name}さん` : '氏名非公開'}
                </Typography>
                <MarkLabel {...scoutMark(s.status)} />
              </Stack>
              <Typography variant="caption" color="text.secondary" display="block" sx={{ mb: 1 }}>
                {formatWhen(s.created_at)}
              </Typography>
              {s.student_email && (
                <Typography variant="body2" sx={{ mb: 1 }}>
                  連絡先メール:{' '}
                  <Link href={mailtoHref(s.student_email)}>{s.student_email}</Link>
                </Typography>
              )}
              <Typography variant="body2" sx={{ whiteSpace: 'pre-wrap' }}>
                {s.message}
              </Typography>
              <Button
                size="small"
                sx={{ mt: 1 }}
                onClick={() => router.push(`/company-portal/students/${s.user_id}`)}
              >
                学生詳細を見る
              </Button>
            </Paper>
          ))}
        </Stack>
      )}

      {total > PAGE_SIZE && (
        <Box sx={{ mt: 2, display: 'flex', gap: 1, alignItems: 'center' }}>
          <Button
            size="small"
            disabled={offset === 0}
            onClick={() => {
              const next = Math.max(offset - PAGE_SIZE, 0)
              setOffset(next)
              void load(next)
            }}
          >
            前へ
          </Button>
          <Typography variant="body2" color="text.secondary">
            {offset + 1}–{Math.min(offset + PAGE_SIZE, total)} / {total}件
          </Typography>
          <Button
            size="small"
            disabled={offset + PAGE_SIZE >= total}
            onClick={() => {
              const next = offset + PAGE_SIZE
              setOffset(next)
              void load(next)
            }}
          >
            次へ
          </Button>
        </Box>
      )}
    </PageContainer>
  )
}

// mailto のアドレスは ? や & が宛先以外のヘッダーとして解釈されないよう、@ の前後を別々にエンコードする。
function mailtoHref(email: string): string {
  const at = email.lastIndexOf('@')
  if (at < 0) return `mailto:${encodeURIComponent(email)}`
  return `mailto:${encodeURIComponent(email.slice(0, at))}@${encodeURIComponent(email.slice(at + 1))}`
}

'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { formatDateTime } from '@/lib/i18n/format'
import { useRouter } from 'next/navigation'
import { Alert, Box, Button, Link, Paper, Stack, Typography } from '@mui/material'
import { MarkLabel } from '@/components/company-portal/MarkLabel'
import { scoutMark } from '@/lib/company/marks'
import { EmptyState } from '@/components/common/EmptyState'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { companyScoutService, type CompanyScout } from '@/lib/company/scouts'

const PAGE_SIZE = 30

function formatWhen(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '—'
  return formatDateTime(d)
}

/** 学生を探す画面の「送信履歴」タブ。旧 /scouts の一覧本体（SOCAIAGENT-918）。 */
export function ScoutHistoryContent() {
  const router = useRouter()
  const [loading, setLoading] = useState(true)
  const [items, setItems] = useState<CompanyScout[]>([])
  const [total, setTotal] = useState(0)
  const [offset, setOffset] = useState(0)
  const [error, setError] = useState('')
  // 「再読み込み」で読み直すページ。失敗した要求の offset を表示中の offset とは別に持つ
  const [failedOffset, setFailedOffset] = useState(0)
  const loadSeq = useRef(0)

  const load = useCallback(async (nextOffset: number) => {
    const seq = ++loadSeq.current
    try {
      const res = await companyScoutService.listScouts({ limit: PAGE_SIZE, offset: nextOffset })
      if (seq !== loadSeq.current) return
      setItems(res.items)
      setTotal(res.total)
      // 表示中のページに合わせる。失敗したときは前のページの位置のまま
      setOffset(nextOffset)
      setError('')
    } catch (e) {
      if (seq !== loadSeq.current) return
      setFailedOffset(nextOffset)
      setError(e instanceof Error ? e.message : '送信履歴を取得できませんでした')
    }
  }, [])

  useEffect(() => {
    load(0).finally(() => setLoading(false))
  }, [load])

  if (loading) {
    return <ListSkeleton rows={3} label="送信履歴を読み込み中" />
  }

  return (
    <>
      <Stack
        direction="row"
        alignItems="center"
        justifyContent="space-between"
        flexWrap="wrap"
        useFlexGap
        spacing={1}
        sx={{ mb: 2 }}
      >
        <Typography variant="body2" color="text.secondary">
          自社から送ったスカウトの状態を確認できます。承諾時に学生が同意した場合だけ、連絡先メールが表示されます。
        </Typography>
        <Button variant="outlined" onClick={() => router.push('/company-portal/scout-templates')}>
          テンプレートを編集
        </Button>
      </Stack>

      {error && (
        <Alert severity="error" sx={{ mb: 2 }} action={<Button onClick={() => void load(failedOffset)}>再読み込み</Button>}>
          {error}
        </Alert>
      )}

      {/* 取得に失敗したときは「送ったことがない」と誤解させない */}
      {items.length === 0 && total === 0 ? (
        error ? null : (
          <Paper variant="outlined">
            <EmptyState
              title="まだ送信したスカウトはありません"
              description="学生カードの「スカウトを送る」から送れます。"
              titleComponent="h2"
              action={
                <Button variant="contained" onClick={() => router.replace('/company-portal/students')}>
                  学生を探す
                </Button>
              }
            />
          </Paper>
        )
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
              {s.job_title && (
                <Typography variant="body2" sx={{ mb: 1 }}>
                  添えた求人: {s.job_title}
                </Typography>
              )}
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
              void load(Math.max(offset - PAGE_SIZE, 0))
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
              void load(offset + PAGE_SIZE)
            }}
          >
            次へ
          </Button>
        </Box>
      )}
    </>
  )
}

// mailto のアドレスは ? や & が宛先以外のヘッダーとして解釈されないよう、@ の前後を別々にエンコードする。
function mailtoHref(email: string): string {
  const at = email.lastIndexOf('@')
  if (at < 0) return `mailto:${encodeURIComponent(email)}`
  return `mailto:${encodeURIComponent(email.slice(0, at))}@${encodeURIComponent(email.slice(at + 1))}`
}

'use client'

import { useEffect, useState } from 'react'
import { z } from 'zod'
import dynamic from 'next/dynamic'
import { Button, Dialog, DialogActions, DialogContent, DialogTitle, Typography } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { companyAuthService } from '@/lib/company/auth'

const loading = <Typography role="status">履歴書PDFを読み込んでいます</Typography>
const Pdf = dynamic(() => import('./SharedResumePdf'), { ssr: false, loading: () => loading })

const resultSchema = z.discriminatedUnion('shared', [
  z.object({ shared: z.literal(true), url: z.string().regex(/^\/api\/company-portal\/resume-pdf#[^#]+$/) }),
  z.object({ shared: z.literal(false), reason: z.enum(['not_shared', 'revoked']) }),
])
type Result = z.infer<typeof resultSchema>
type Props = { scope: 'applications' | 'students'; id: number; onClose: () => void }

export function SharedResumeDialog({ scope, id, onClose }: Props) {
  const [result, setResult] = useState<Result | null>(null)
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    void (async () => {
      try {
        const res = await fetch(`/api/company-portal/${scope}/${id}/resume`, {
          headers: companyAuthService.getAuthHeaders(),
          cache: 'no-store',
          signal: controller.signal,
        })
        if (res.status === 403) throw new Error('この履歴書へのアクセス権がありません。')
        if (!res.ok) throw new Error('履歴書の共有状況を読み込めませんでした。')
        const parsed = resultSchema.safeParse(await res.json())
        if (!parsed.success) throw new Error('履歴書の共有状況を読み込めませんでした。')
        if (!controller.signal.aborted) setResult(parsed.data)
      } catch (cause) {
        if (!controller.signal.aborted) {
          setError(cause instanceof Error ? cause.message : '履歴書を読み込めませんでした。')
        }
      }
    })()
    return () => controller.abort()
  }, [scope, id, attempt])

  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="md" aria-labelledby="shared-resume-title">
      <DialogTitle id="shared-resume-title">共有された履歴書</DialogTitle>
      <DialogContent>
        {error ? (
          <Alert severity="error" action={<Button onClick={() => {
            setError('')
            setResult(null)
            setAttempt((value) => value + 1)
          }}>再読み込み</Button>}>{error}</Alert>
        ) : result === null ? loading : result.shared ? (
          <Pdf url={result.url} onError={() => setError('PDFを表示できませんでした。再読み込みすると共有状況を確認できます。')} />
        ) : (
          <Typography>{result.reason === 'revoked' ? '履歴書の共有は取り消されました。' : '履歴書は共有されていません。'}</Typography>
        )}
      </DialogContent>
      <DialogActions><Button onClick={onClose}>閉じる</Button></DialogActions>
    </Dialog>
  )
}

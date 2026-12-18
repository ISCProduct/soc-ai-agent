'use client'

import { useEffect, useState } from 'react'
import { Suspense } from 'react'
import { useRouter, useSearchParams } from 'next/navigation'
import { Box, Button, Paper, Typography } from '@mui/material'
import CheckCircleIcon from '@mui/icons-material/CheckCircle'
import ErrorIcon from '@mui/icons-material/Error'
import { BACKEND_URL } from '@/lib/backend-url'
import { PageLoading } from '@/components/common/PageLoading'
import { RATE_LIMITED_MESSAGE } from '@/lib/auth'

function VerifyEmailContent() {
  const searchParams = useSearchParams()
  const router = useRouter()
  const [status, setStatus] = useState<'loading' | 'success' | 'error'>('loading')
  const [message, setMessage] = useState('')

  useEffect(() => {
    const token = searchParams.get('token')
    if (!token) {
      setStatus('error')
      setMessage('認証トークンが見つかりません。')
      return
    }

    fetch(`${BACKEND_URL}/api/auth/verify-email?token=${encodeURIComponent(token)}`)
      .then(async (res) => {
        const data: { message?: unknown } = await res.json().catch(() => ({}))
        if (res.ok) {
          setStatus('success')
          setMessage(typeof data.message === 'string' && data.message ? data.message : 'メールアドレスを確認しました。')
        } else {
          setStatus('error')
          // 失敗の本文(オブジェクト)はそのまま出さない。429 は速度制限なので、リンクの問題とは言わない(SOCAIAGENT-991)。
          setMessage(res.status === 429 ? RATE_LIMITED_MESSAGE : '認証に失敗しました。リンクが期限切れか無効です。')
        }
      })
      .catch(() => {
        setStatus('error')
        setMessage('通信エラーが発生しました。')
      })
  }, [searchParams])

  return (
    <Box sx={{ minHeight: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center', bgcolor: 'background.default' }}>
      <Paper sx={{ p: { xs: 2, sm: 4 }, maxWidth: 440, width: '100%', textAlign: 'center', borderRadius: 2 }}>
        {status === 'loading' && (
          <PageLoading message="認証中..." fullScreen={false} showBrand={false} sx={{ minHeight: 80 }} />
        )}
        {status === 'success' && (
          <>
            <CheckCircleIcon sx={{ fontSize: 56, color: '#34a853', mb: 2 }} />
            <Typography variant="h6" fontWeight="bold" sx={{ mb: 1 }}>
              認証完了
            </Typography>
            <Typography color="text.secondary" sx={{ mb: 3 }}>{message}</Typography>
            <Button variant="contained" onClick={() => router.push('/login')}>
              ログインする
            </Button>
          </>
        )}
        {status === 'error' && (
          <>
            <ErrorIcon sx={{ fontSize: 56, color: '#ea4335', mb: 2 }} />
            <Typography variant="h6" fontWeight="bold" sx={{ mb: 1 }}>
              認証エラー
            </Typography>
            <Typography color="text.secondary" sx={{ mb: 3 }}>{message}</Typography>
            <Button variant="outlined" onClick={() => router.push('/login')}>
              ログインページへ
            </Button>
          </>
        )}
      </Paper>
    </Box>
  )
}

export default function PageContent() {
  return (
    <Suspense
      fallback={
        <Box sx={{ minHeight: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center', bgcolor: 'background.default' }}>
          <Paper sx={{ p: { xs: 2, sm: 4 }, maxWidth: 440, width: '100%', textAlign: 'center', borderRadius: 2 }}>
            <PageLoading message="認証中..." fullScreen={false} showBrand={false} sx={{ minHeight: 80 }} />
          </Paper>
        </Box>
      }
    >
      <VerifyEmailContent />
    </Suspense>
  )
}

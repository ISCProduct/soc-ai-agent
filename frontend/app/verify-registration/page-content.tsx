'use client'

import { ErrorState } from '@/components/common/ErrorState'
import { UserFacingApiError } from '@/lib/user-facing-error'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { useEffect, useState } from 'react'
import { Suspense } from 'react'
import { useSearchParams, useRouter } from 'next/navigation'
import {
  Box,
  Card,
  CardContent,
  Typography,
  TextField,
  Button,
  CircularProgress,
  MenuItem,
} from '@mui/material'
import { authService } from '@/lib/auth'
import { TermsConsentField, useTermsConsent } from '@/components/auth/TermsConsentField'
import { TermsVersionError } from '@/lib/terms'
import { CERTIFICATION_OPTIONS, joinCertifications } from '@/lib/profile'
import { PageLoading } from '@/components/common/PageLoading'

function VerifyRegistrationContent() {
  const searchParams = useSearchParams()
  const router = useRouter()
  const token = searchParams.get('token') ?? ''

  const [verifying, setVerifying] = useState(true)
  const [email, setEmail] = useState('')
  const [tokenError, setTokenError] = useState<{ message: string; retryable: boolean } | null>(null)
  const [verifyAttempt, setVerifyAttempt] = useState(0)

  // フォーム
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const [targetLevel, setTargetLevel] = useState('新卒')
  const [certificationsAcquired, setCertificationsAcquired] = useState<string[]>([])
  const [certificationsInProgress, setCertificationsInProgress] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [submitError, setSubmitError] = useState('')
  const consent = useTermsConsent()

  useEffect(() => {
    if (!token) {
      setTokenError({ message: '登録リンクが見つかりません。メールのリンクを開き直してください。', retryable: false })
      setVerifying(false)
      return
    }
    let active = true
    setVerifying(true)
    setTokenError(null)
    authService.verifyRegistration(token)
      .then(({ email }) => {
        if (active) setEmail(email)
      })
      .catch((error: unknown) => {
        if (!active) return
        const apiError = error instanceof UserFacingApiError ? error : null
        setTokenError({
          message: apiError?.message ?? '登録リンクを確認できませんでした。通信状態を確認してください。',
          retryable: !apiError || apiError.status >= 500 || apiError.status === 429,
        })
      })
      .finally(() => {
        if (active) setVerifying(false)
      })
    return () => { active = false }
  }, [token, verifyAttempt])

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!consent.canSubmit || submitting) return
    setSubmitError('')
    setSubmitting(true)
    try {
      const response = await authService.register(
        email,
        password,
        name,
        targetLevel,
        joinCertifications(certificationsAcquired),
        certificationsInProgress,
        token,
        consent.versions,
      )
      await authService.saveAuth(response)
      router.push('/')
    } catch (err: unknown) {
      if (err instanceof TermsVersionError) consent.reload()
      setSubmitError(err instanceof Error ? err.message : String(err))
    } finally {
      setSubmitting(false)
    }
  }

  if (verifying) {
    return (
      <PageLoading message="登録情報を確認中..." sx={{ bgcolor: 'background.default' }} />
    )
  }

  if (tokenError) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', alignItems: 'center', minHeight: '100vh', p: 2 }}>
        <Card sx={{ maxWidth: 450, width: '100%' }}>
          <CardContent sx={{ p: { xs: 2, sm: 4 } }}>
            <ErrorState title={tokenError.message} onRetry={tokenError.retryable ? () => setVerifyAttempt((attempt) => attempt + 1) : undefined} />
            <Button sx={{ mt: 2 }} onClick={() => router.push('/login')}>
              ログインページへ
            </Button>
          </CardContent>
        </Card>
      </Box>
    )
  }

  return (
    <Box sx={{ display: 'flex', justifyContent: 'center', alignItems: 'center', minHeight: '100vh', p: 2 }}>
      <Card sx={{ maxWidth: 450, width: '100%' }}>
        <CardContent sx={{ p: { xs: 2, sm: 4 } }}>
          <Typography variant="h5" component="h1" fontWeight="bold" gutterBottom>
            アカウント情報の入力
          </Typography>
          <Typography variant="body2" color="text.secondary" sx={{ mb: 3 }}>
            {email} でアカウントを作成します。
          </Typography>

          {submitError && <ErrorAlert error={submitError} sx={{ mb: 2 }} onClose={() => setSubmitError('')} />}

          <Box component="form" onSubmit={handleSubmit}>
            <TextField
              fullWidth
              label="名前"
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
              sx={{ mb: 2 }}
            />
            <TextField
              fullWidth
              label="パスワード"
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
              autoComplete="new-password"
              sx={{ mb: 2 }}
            />
            <TextField
              fullWidth
              select
              label="区分"
              value={targetLevel}
              onChange={(e) => setTargetLevel(e.target.value)}
              sx={{ mb: 2 }}
            >
              <MenuItem value="新卒">新卒</MenuItem>
              <MenuItem value="中途">中途</MenuItem>
            </TextField>
            <TextField
              fullWidth
              select
              label="取得資格"
              value={certificationsAcquired}
              onChange={(e) =>
                setCertificationsAcquired(
                  typeof e.target.value === 'string' ? e.target.value.split(',') : e.target.value,
                )
              }
              SelectProps={{
                multiple: true,
                renderValue: (selected) => (selected as string[]).join(', '),
              }}
              helperText="複数選択可"
              sx={{ mb: 2 }}
            >
              {CERTIFICATION_OPTIONS.map((option) => (
                <MenuItem key={option} value={option}>
                  {option}
                </MenuItem>
              ))}
            </TextField>
            <TextField
              fullWidth
              label="勉強中の資格"
              value={certificationsInProgress}
              onChange={(e) => setCertificationsInProgress(e.target.value)}
              placeholder="例: 応用情報技術者、AWS SAA（改行区切り可）"
              multiline
              minRows={2}
              sx={{ mb: 3 }}
            />
            <TermsConsentField consent={consent} disabled={submitting} />
            <Button
              type="submit"
              fullWidth
              variant="contained"
              size="large"
              disabled={submitting || !consent.canSubmit}
            >
              {submitting ? <CircularProgress size={24} /> : '登録を完了する'}
            </Button>
          </Box>
        </CardContent>
      </Card>
    </Box>
  )
}

export default function PageContent() {
  return (
    <Suspense
      fallback={<PageLoading message="登録情報を確認中..." sx={{ bgcolor: 'background.default' }} />}
    >
      <VerifyRegistrationContent />
    </Suspense>
  )
}

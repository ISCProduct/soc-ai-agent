'use client'

import { useState, useEffect, Suspense } from 'react'
import { useRouter, useSearchParams } from 'next/navigation'
import {
  Box,
  Card,
  CardContent,
  TextField,
  Button,
  Typography,
} from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { authService, TenantRedirectError } from '@/lib/auth'
import { PageLoading } from '@/components/common/PageLoading'

function RegisterConfirmForm() {
  const router = useRouter()
  const searchParams = useSearchParams()
  const token = searchParams.get('token') || ''

  const [email, setEmail] = useState('')
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [passwordTouched, setPasswordTouched] = useState(false)
  const [confirmTouched, setConfirmTouched] = useState(false)
  const [loading, setLoading] = useState(true)
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState('')
  // 別の学校のページで登録しようとしたときの、所属の学校のページ（SOCAIAGENT-988）
  const [guideUrl, setGuideUrl] = useState('')
  const [tokenError, setTokenError] = useState('')

  const passwordTooShort = passwordTouched && password !== '' && password.length < 8
  const passwordMismatch = confirmTouched && confirmPassword !== '' && password !== confirmPassword

  useEffect(() => {
    if (!token) {
      setTokenError('無効な登録リンクです。')
      setLoading(false)
      return
    }
    authService.verifyRegistration(token)
      .then(({ email }) => {
        setEmail(email)
      })
      .catch((err: unknown) => {
        const message = err instanceof Error ? err.message : String(err)
        setTokenError(message || '無効または期限切れの登録リンクです。')
      })
      .finally(() => setLoading(false))
  }, [token])

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')

    if (password.length < 8) {
      setError('パスワードは8文字以上で入力してください。')
      return
    }
    if (password !== confirmPassword) {
      setError('パスワードが一致しません。')
      return
    }

    setSubmitting(true)
    try {
      const response = await authService.register(email, password, name, '新卒', '', '', token)
      await authService.saveAuth(response)
      router.push('/')
    } catch (err: unknown) {
      const message = err instanceof Error ? err.message : String(err)
      setError(message || '登録に失敗しました。')
      setGuideUrl(err instanceof TenantRedirectError ? err.redirectUrl : '')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Box
      sx={{
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        minHeight: '100vh',
        bgcolor: 'background.default',
        p: 2,
      }}
    >
      <Card sx={{ maxWidth: 450, width: '100%' }}>
        <CardContent sx={{ p: { xs: 2, sm: 4 } }}>
          <Typography variant="h5" component="h1" align="center" gutterBottom fontWeight="bold">
            会員登録の完了
          </Typography>

          {loading ? (
            <PageLoading message="確認情報を読み込み中" fullScreen={false} showBrand={false} sx={{ minHeight: 112 }} />
          ) : tokenError ? (
            <Alert severity="error">{tokenError}</Alert>
          ) : (
            <>
              <Typography variant="body2" color="text.secondary" sx={{ mb: 3 }}>
                {email} での登録を完了します。お名前とパスワードを設定してください。
              </Typography>

              {error && (
                <Alert severity="error" sx={{ mb: 2 }}>
                  {error}
                  {guideUrl && (
                    <Box component="span" sx={{ display: 'block', mt: 1 }}>
                      <a href={guideUrl} className="auth-link">
                        所属の学校のページを開く
                      </a>
                    </Box>
                  )}
                </Alert>
              )}

              <Box component="form" onSubmit={handleSubmit}>
                <TextField
                  fullWidth
                  label="お名前"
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
                  onBlur={() => setPasswordTouched(true)}
                  required
                  autoComplete="new-password"
                  error={passwordTooShort}
                  helperText={passwordTooShort ? 'パスワードは8文字以上で入力してください' : '8文字以上で入力してください'}
                  sx={{ mb: 2 }}
                />
                <TextField
                  fullWidth
                  label="パスワード（確認）"
                  type="password"
                  value={confirmPassword}
                  onChange={(e) => setConfirmPassword(e.target.value)}
                  onBlur={() => setConfirmTouched(true)}
                  required
                  autoComplete="new-password"
                  error={passwordMismatch}
                  helperText={passwordMismatch ? 'パスワードが一致しません' : ' '}
                  sx={{ mb: 3 }}
                />
                <Button
                  type="submit"
                  fullWidth
                  variant="contained"
                  size="large"
                  disabled={submitting || password.length < 8 || password !== confirmPassword}
                >
                  登録を完了する
                </Button>
              </Box>
            </>
          )}
        </CardContent>
      </Card>
    </Box>
  )
}

export default function PageContent() {
  return (
    <Suspense fallback={<PageLoading message="登録確認画面を読み込み中" showBrand={false} sx={{ bgcolor: 'background.default' }} />}>
      <RegisterConfirmForm />
    </Suspense>
  )
}

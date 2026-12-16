'use client'

import { FormEvent, Suspense, useMemo, useState } from 'react'
import { useRouter, useSearchParams } from 'next/navigation'
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  CircularProgress,
  TextField,
  Typography,
} from '@mui/material'
import { companyAuthService } from '@/lib/company/auth'
import { TermsConsentField, useTermsConsent } from '@/components/auth/TermsConsentField'
import { TermsVersionError } from '@/lib/terms'

function SetupContent() {
  const router = useRouter()
  const searchParams = useSearchParams()
  const token = useMemo(() => searchParams.get('token') || '', [searchParams])
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const consent = useTermsConsent()

  const handleSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (!consent.canSubmit || loading) return
    if (!token) {
      setError('招待トークンが見つかりません')
      return
    }
    setError('')
    setLoading(true)
    try {
      await companyAuthService.acceptInvite(token, password, name || undefined, consent.versions)
      router.push('/company-portal')
    } catch (err) {
      if (err instanceof TermsVersionError) consent.reload()
      // 理由（パスワード違い・無効化・回数制限・期限切れなど）は companyAuthService が日本語にしている
      setError(err instanceof Error ? err.message : '招待の受諾に失敗しました。リンクの有効期限を確認してください')
      // 成功時は遷移するまで無効のままにして二重送信させない
      setLoading(false)
    }
  }

  return (
    <Box
      sx={{
        display: 'flex',
        justifyContent: 'center',
        alignItems: 'center',
        minHeight: '100vh',
        bgcolor: 'background.default',
        p: 2,
      }}
    >
      <Card sx={{ maxWidth: 450, width: '100%' }}>
        <CardContent sx={{ p: { xs: 2, sm: 4 } }}>
          <Typography variant="h5" fontWeight="bold" gutterBottom>
            企業アカウントの有効化
          </Typography>
          <Typography variant="body2" color="text.secondary" sx={{ mb: 3 }}>
            パスワードを設定してログインを完了してください。
          </Typography>

          {!token && <Alert severity="error" sx={{ mb: 2 }}>招待リンクが無効です</Alert>}
          {error && <Alert severity="error" sx={{ mb: 2 }}>{error}</Alert>}

          <Box component="form" onSubmit={handleSubmit}>
            <TextField
              fullWidth
              label="お名前（任意）"
              value={name}
              onChange={(e) => setName(e.target.value)}
              sx={{ mb: 2 }}
            />
            <TextField
              fullWidth
              label="パスワード（8文字以上）"
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
              autoComplete="new-password"
              sx={{ mb: 3 }}
            />
            <TermsConsentField consent={consent} disabled={loading} />
            <Button
              type="submit"
              fullWidth
              variant="contained"
              size="large"
              disabled={loading || !token || !consent.canSubmit}
            >
              {loading ? <CircularProgress size={24} /> : '有効化してログイン'}
            </Button>
          </Box>
        </CardContent>
      </Card>
    </Box>
  )
}

export default function CompanyPortalSetupPage() {
  return (
    <Suspense
      fallback={(
        <Box sx={{ display: 'flex', justifyContent: 'center', alignItems: 'center', minHeight: '100vh' }}>
          <CircularProgress />
        </Box>
      )}
    >
      <SetupContent />
    </Suspense>
  )
}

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
import { companyAuthService, InviteLinkError } from '@/lib/company/auth'
import { TermsConsentField, useTermsConsent } from '@/components/auth/TermsConsentField'
import { TermsVersionError } from '@/lib/terms'
import { PageLoading } from '@/components/common/PageLoading'

const INVITE_LINK_NEXT_ACTION =
  '招待メールのリンクをもう一度開いてください。開けない場合や期限が切れている場合は、招待した方に招待の再送を依頼してください。'

function SetupContent() {
  const router = useRouter()
  const searchParams = useSearchParams()
  const token = useMemo(() => searchParams.get('token') || '', [searchParams])
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [linkError, setLinkError] = useState(false)
  const [loading, setLoading] = useState(false)
  const consent = useTermsConsent()

  const handleSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (!consent.canSubmit || loading) return
    if (!token) return
    setError('')
    setLinkError(false)
    setLoading(true)
    try {
      await companyAuthService.acceptInvite(token, password, name || undefined, consent.versions)
      router.push('/company-portal')
    } catch (err) {
      if (err instanceof TermsVersionError) consent.reload()
      // 理由（パスワード違い・無効化・回数制限・期限切れなど）は companyAuthService が日本語にしている
      setError(err instanceof Error ? err.message : '招待の受諾に失敗しました。リンクの有効期限を確認してください')
      setLinkError(err instanceof InviteLinkError)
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
          <Typography variant="h5" component="h1" fontWeight="bold" gutterBottom>
            企業アカウントの有効化
          </Typography>
          <Typography variant="body2" color="text.secondary" sx={{ mb: 3 }}>
            パスワードを設定してログインを完了してください。
          </Typography>

          {(!token || error) && (
            <Alert severity="error" sx={{ mb: 2 }}>
              <div>{token ? error : '招待リンクが無効です。'}</div>
              {(!token || linkError) && <div>{INVITE_LINK_NEXT_ACTION}</div>}
            </Alert>
          )}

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
      fallback={<PageLoading message="アカウント設定を読み込み中" sx={{ bgcolor: 'background.default' }} />}
    >
      <SetupContent />
    </Suspense>
  )
}

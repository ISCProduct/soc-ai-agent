'use client'

import { FormEvent, useState } from 'react'
import { useRouter } from 'next/navigation'
import Link from 'next/link'
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  TextField,
  Typography,
} from '@mui/material'
import { StudentThemeToggle } from '@/components/layout/StudentThemeToggle'
import { companyAuthService } from '@/lib/company/auth'

export function CompanyPortalLoginContent() {
  const router = useRouter()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)

  const handleSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    setError('')
    setLoading(true)
    try {
      await companyAuthService.login(email, password)
      router.push('/company-portal')
    } catch (err) {
      // 理由（パスワード違い・無効化・回数制限・期限切れなど）は companyAuthService が日本語にしている
      setError(err instanceof Error ? err.message : 'ログインに失敗しました。時間をおいて再度お試しください。')
      // 成功時は遷移するまで無効のままにして二重送信させない
      setLoading(false)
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
        p: { xs: 2, sm: 3 },
      }}
    >
      <Card sx={{ maxWidth: 520, width: '100%' }}>
        <CardContent sx={{ p: { xs: 3, sm: 5 } }}>
          <Typography variant="h4" component="h1" align="center" gutterBottom fontWeight="bold">
            IT業界キャリアエージェント
          </Typography>
          <Typography variant="body2" align="center" color="text.secondary" sx={{ mb: 3 }}>
            企業担当者ログイン
          </Typography>

          {error && (
            <Alert severity="error" sx={{ mb: 2 }}>
              {error}
            </Alert>
          )}

          <Box component="form" onSubmit={handleSubmit}>
            <TextField
              fullWidth
              label="メールアドレス"
              type="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              required
              autoComplete="username"
              slotProps={{ htmlInput: { inputMode: 'email' } }}
              sx={{ mb: 2 }}
            />
            <TextField
              fullWidth
              label="パスワード"
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
              autoComplete="current-password"
              sx={{ mb: 3 }}
            />
            <Button
              type="submit"
              fullWidth
              variant="contained"
              size="large"
              disabled={loading}
            >
              ログイン
            </Button>
          </Box>

          <Box sx={{ textAlign: 'center', mt: 2 }}>
            <Link href="/company-portal/forgot-password" className="auth-link">
              パスワードをお忘れですか？
            </Link>
          </Box>

          <Box sx={{ textAlign: 'center', mt: 1.5 }}>
            <Link href="/company-portal/register" className="auth-link">
              アカウントを作成
            </Link>
          </Box>

          <Box sx={{ mt: 3, display: 'flex', justifyContent: 'center' }}>
            <StudentThemeToggle />
          </Box>
        </CardContent>
      </Card>
    </Box>
  )
}

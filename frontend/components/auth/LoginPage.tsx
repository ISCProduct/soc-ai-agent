'use client'

import { useState, useEffect } from 'react'
import {
  Box,
  Card,
  CardContent,
  TextField,
  Button,
  Typography,
  Tabs,
  Tab,
  Divider,
} from '@mui/material'
import ErrorOutlineIcon from '@mui/icons-material/ErrorOutline'
import { Alert } from '@/components/common/Alert'
import GitHubIcon from '@mui/icons-material/GitHub'
import GoogleIcon from '@mui/icons-material/Google'
import Link from 'next/link'
import { authService, AuthResponse } from '@/lib/auth'
import { GUEST_LIMITATIONS } from '@/lib/guest-limits'
import { StudentThemeToggle } from '@/components/layout/StudentThemeToggle'
import { oauthStartUrl } from '@/lib/tenant'
import { TabPanel, tabA11yProps } from '@/components/common/TabPanel'
import { SchoolLoginByEmail, SchoolLoginError, SchoolLoginPrimary } from '@/components/auth/SchoolLoginSection'

const AUTH_TABS_ID = 'auth'

const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

/**
 * メールの形式の誤りの文（#2218）。何が起きたか＋次にすることの形にし、先頭に字形を付ける
 * （エラーの色は comfortable では黒になるので、色だけでは誤りと分からない）。
 * 次にすることは、@ の抜け・ドメインのドットの抜けなど、どの誤りにも当てはまるよう、正しい形の例で示す。
 */
function EmailFormatError() {
  return (
    <Box component="span" sx={{ display: 'inline-flex', alignItems: 'flex-start', gap: 0.5 }}>
      <ErrorOutlineIcon aria-hidden sx={{ fontSize: '1rem', mt: '1px' }} />
      メールアドレスの形式が正しくありません。name@example.com のように入力してください
    </Box>
  )
}

interface LoginPageProps {
  onAuthSuccess: (authResponse: AuthResponse) => void
  /** 0: ログイン, 1: 新規登録 */
  initialTab?: number
  /** 学校の URL（?school=）から来たときの学校。学校のアカウントでのログインを一番上に出す（SOCAIAGENT-858） */
  schoolId?: number
  /** 学校のアカウントでのログインの失敗の理由（?error=）と問い合わせ番号（?ref=） */
  loginErrorCode?: string | null
  loginErrorRef?: string | null
}

export function LoginPage({ onAuthSuccess, initialTab = 0, schoolId, loginErrorCode = null, loginErrorRef = null }: LoginPageProps) {
  const [tabValue, setTabValue] = useState(initialTab)
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [emailTouched, setEmailTouched] = useState(false)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  // 新規登録: メール送信完了状態
  const [registrationEmailSent, setRegistrationEmailSent] = useState(false)
  // ログイン: 未認証エラー時に再送ボタンを出す / 再送後の案内
  const [canResend, setCanResend] = useState(false)
  const [resendNotice, setResendNotice] = useState('')

  const emailInvalid = emailTouched && email !== '' && !EMAIL_PATTERN.test(email)

  useEffect(() => {
    setTabValue(initialTab)
  }, [initialTab])

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    setCanResend(false)
    setResendNotice('')
    setLoading(true)
    try {
      const response = await authService.login(email, password)
      await authService.saveAuth(response)
      onAuthSuccess(response)
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : String(err)
      if (msg === 'email_not_verified') {
        setError('メールアドレスが未確認です。登録時に送信された確認メールをご確認ください。リンクの期限（24時間）が切れた場合は、再送できます。')
        setCanResend(true)
      } else if (msg === 're_verification_required') {
        setError('10日以上ログインがなかったため、再認証メールを送信しました。メールをご確認ください。')
      } else {
        setError(msg)
      }
    } finally {
      setLoading(false)
    }
  }

  const handleResendVerification = async () => {
    setResendNotice('')
    setLoading(true)
    try {
      await authService.resendVerification(email)
      setError('')
      setResendNotice('該当するアカウントがある場合は、認証メールを送信しました。届かない場合は、迷惑メールフォルダもご確認ください。')
      setCanResend(false)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setLoading(false)
    }
  }

  const handleRequestRegistration = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    setLoading(true)
    try {
      await authService.requestRegistration(email)
      setRegistrationEmailSent(true)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setLoading(false)
    }
  }

  const handleGuestLogin = async () => {
    setError('')
    setLoading(true)
    try {
      const response = await authService.createGuest()
      await authService.saveAuth(response)
      onAuthSuccess(response)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setLoading(false)
    }
  }

  const handleOAuthLogin = (provider: 'google' | 'github') => {
    // 自サイトの開始ルートで照合値を httpOnly Cookie に入れてから、Backend の OAuth へ進む (SOCAIAGENT-683)。
    // fetch ではなくナビゲートする（Backend の state Cookie を Backend のオリジンで設定させるため）
    window.location.href = oauthStartUrl(provider, window.location.hostname)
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
            4万社から最適な企業を選定
          </Typography>

          <SchoolLoginError code={loginErrorCode} refId={loginErrorRef} />
          {schoolId && <SchoolLoginPrimary key={schoolId} schoolId={schoolId} />}

          {error && (
            <Alert
              severity="error"
              sx={{ mb: 2 }}
              action={
                canResend ? (
                  <Button color="inherit" size="small" disabled={loading || !EMAIL_PATTERN.test(email)} onClick={handleResendVerification}>
                    認証メールを再送
                  </Button>
                ) : undefined
              }
            >
              {error}
            </Alert>
          )}
          {resendNotice && (
            <Alert role="alert" severity="success" sx={{ mb: 2 }}>
              {resendNotice}
            </Alert>
          )}

          <Tabs value={tabValue} onChange={(_, v) => setTabValue(v)} sx={{ mb: 3 }}>
            <Tab label="ログイン" {...tabA11yProps(AUTH_TABS_ID, 0)} />
            <Tab label="新規登録" {...tabA11yProps(AUTH_TABS_ID, 1)} />
          </Tabs>

          <TabPanel idPrefix={AUTH_TABS_ID} value={0} selectedValue={tabValue}>
            <Box component="form" onSubmit={handleLogin}>
              <TextField
                fullWidth
                label="メールアドレス"
                type="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                onBlur={() => setEmailTouched(true)}
                error={emailInvalid}
                helperText={emailInvalid ? <EmailFormatError /> : ' '}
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
                sx={{ mb: 1 }}
              />
              <Box sx={{ textAlign: 'right', mt: -1, mb: 2 }}>
                <Link href="/forgot-password" className="auth-link">
                  パスワードをお忘れですか？
                </Link>
              </Box>
              <Button
                type="submit"
                fullWidth
                variant="contained"
                size="large"
                disabled={loading || emailInvalid}
              >
                ログイン
              </Button>
            </Box>
          </TabPanel>

          <TabPanel idPrefix={AUTH_TABS_ID} value={1} selectedValue={tabValue}>
            {registrationEmailSent ? (
              <Alert role="alert" severity="success">
                <strong>確認メールを送信しました</strong><br />
                {email} 宛に確認リンクを送りました。メールを確認して登録を完了してください。
              </Alert>
            ) : (
              <Box component="form" onSubmit={handleRequestRegistration}>
                <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
                  まずメールアドレスを入力してください。確認リンクをお送りします。
                </Typography>
                <TextField
                  fullWidth
                  label="メールアドレス"
                  type="email"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  onBlur={() => setEmailTouched(true)}
                  error={emailInvalid}
                  helperText={emailInvalid ? <EmailFormatError /> : ' '}
                  required
                  autoComplete="email"
                  slotProps={{ htmlInput: { inputMode: 'email' } }}
                  sx={{ mb: 3 }}
                />
                <Button
                  type="submit"
                  fullWidth
                  variant="contained"
                  size="large"
                  disabled={loading || emailInvalid}
                >
                  確認メールを送る
                </Button>
              </Box>
            )}
          </TabPanel>

          <Divider sx={{ my: 3 }}>または</Divider>

          <Box sx={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
            {!schoolId && <SchoolLoginByEmail />}
            <Button
              fullWidth
              variant="outlined"
              startIcon={<GoogleIcon />}
              onClick={() => handleOAuthLogin('google')}
              disabled={loading}
            >
              Googleでログイン
            </Button>
            <Button
              fullWidth
              variant="outlined"
              startIcon={<GitHubIcon />}
              onClick={() => handleOAuthLogin('github')}
              disabled={loading}
            >
              GitHubでログイン
            </Button>
            <Button
              fullWidth
              variant="text"
              onClick={handleGuestLogin}
              disabled={loading}
            >
              ゲストとして続ける
            </Button>
            <Typography variant="caption" color="text.secondary" sx={{ display: 'block', px: 0.5 }}>
              ゲストでは以下が利用できません: {GUEST_LIMITATIONS.join(' / ')}。
              あとからアカウント登録すると解放されます。
            </Typography>
          </Box>

          <Divider sx={{ my: 3 }} />
          <StudentThemeToggle />
        </CardContent>
      </Card>
    </Box>
  )
}

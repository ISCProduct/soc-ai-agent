'use client'

import { ErrorAlert } from '@/components/common/ErrorAlert'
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
import { authService, AuthResponse, TenantRedirectError } from '@/lib/auth'
import { GUEST_LIMITATIONS } from '@/lib/guest-limits'
import { StudentThemeToggle } from '@/components/layout/StudentThemeToggle'
import { goToTenantUrl, oauthStartUrl } from '@/lib/tenant'
import { TabPanel, tabA11yProps } from '@/components/common/TabPanel'

const AUTH_TABS_ID = 'auth'

const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

/** Backend が Google・GitHub のログインの失敗で /login?error= に付けて戻す理由。知らない値は出さない。 */
const LOGIN_ERROR_MESSAGES: Record<string, string> = {
  auth_failed: 'ログインできませんでした。もう一度お試しください。',
}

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
  /** Google・GitHub のログインの失敗の理由（?error=） */
  loginErrorCode?: string | null
  /** 学園の判別で移ってきた理由（?reason=。SOCAIAGENT-988） */
  reason?: string | null
}

/** 学園の判別で移ってきたときの案内（SOCAIAGENT-988）。色だけに頼らず文で伝える */
const REASON_NOTICES: Record<string, { severity: 'info' | 'warning'; text: string }> = {
  tenant_redirect: { severity: 'info', text: '所属の学校のページでもう一度ログインしてください。' },
  email_unverified: {
    severity: 'warning',
    text: 'このメールアドレスは確認が済んでいないため、学校のアカウントとして登録できません。GitHub などでメールアドレスを確認してからもう一度ログインするか、「新規登録」からメールアドレスで登録してください。',
  },
  outside_domain: {
    severity: 'warning',
    text: 'この学校のページでは、この学校のメールアドレスで登録してください。学校のメールアドレス以外で使う場合は、トップページから登録してください。',
  },
  not_member: {
    severity: 'warning',
    text: 'このアカウントは、この学校のページでは使えません。所属の学校のページ、またはトップページからログインしてください。',
  },
  tenant_mismatch: {
    severity: 'warning',
    text: 'このアカウントは、このページではご利用いただけません。所属の学校のページ、または学校のメールアドレスでログインしてください。',
  },
}

export function LoginPage({ onAuthSuccess, initialTab = 0, loginErrorCode = null, reason = null }: LoginPageProps) {
  const [dismissedLoginErrorCode, setDismissedLoginErrorCode] = useState<string | null>(null)
  const loginErrorMessage = loginErrorCode && Object.hasOwn(LOGIN_ERROR_MESSAGES, loginErrorCode) ? LOGIN_ERROR_MESSAGES[loginErrorCode] : null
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
  // 学園の判別: 所属の学校のページの URL（拒否のときの案内）と、学園のページへ移る途中か
  const [guideUrl, setGuideUrl] = useState('')
  const [movingToTenant, setMovingToTenant] = useState('')
  const reasonNotice = reason ? REASON_NOTICES[reason] : undefined

  const emailInvalid = emailTouched && email !== '' && !EMAIL_PATTERN.test(email)

  useEffect(() => {
    setTabValue(initialTab)
  }, [initialTab])

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    setCanResend(false)
    setResendNotice('')
    setGuideUrl('')
    setLoading(true)
    try {
      const response = await authService.login(email, password)
      await authService.saveAuth(response)
      onAuthSuccess(response)
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : String(err)
      if (err instanceof TenantRedirectError && !err.mismatch) {
        // 学園のページへ移る。このホストではログインしない（J4）。入力したメールアドレスは URL に載せない
        // 学園の /auth/callback へはログインした状態で移る（SOCAIAGENT-988 の受け渡し）。それ以外は学園で改めてログイン
        setMovingToTenant(
          new URL(err.redirectUrl).pathname === '/auth/callback'
            ? '学校のページへ移動しています。'
            : '所属の学校のページへ移ります。移った先で、もう一度ログインしてください。'
        )
        goToTenantUrl(err.redirectUrl)
      } else if (err instanceof TenantRedirectError) {
        setError(err.message)
        setGuideUrl(err.redirectUrl)
      } else if (msg === 'email_not_verified') {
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
            ログイン・新規登録
          </Typography>
          <Typography variant="body2" align="center" color="text.secondary" sx={{ mb: 3 }}>
            4万社の中から、あなたに合いそうな企業を探せます
          </Typography>

          {loginErrorCode !== dismissedLoginErrorCode && loginErrorMessage && (
            <ErrorAlert error={loginErrorMessage} sx={{ mb: 2 }} onClose={() => setDismissedLoginErrorCode(loginErrorCode)} />
          )}
          {reasonNotice && (
            <Alert severity={reasonNotice.severity} sx={{ mb: 2 }}>
              {reasonNotice.text}
            </Alert>
          )}
          {movingToTenant && (
            <Alert role="status" severity="info" sx={{ mb: 2 }}>
              {movingToTenant}
            </Alert>
          )}

          {error && (
            <ErrorAlert error={error} onClose={() => setError('')}>
              {guideUrl && (
                <Box component="span" sx={{ display: 'block', mt: 1 }}>
                  <a href={guideUrl} className="auth-link">
                    所属の学校のページを開く
                  </a>
                </Box>
              )}
              {canResend && (
                <Box sx={{ mt: 1 }}>
                  <Button color="inherit" size="small" disabled={loading || !EMAIL_PATTERN.test(email)} onClick={handleResendVerification}>
                    認証メールを再送
                  </Button>
                </Box>
              )}
            </ErrorAlert>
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
            <Typography variant="caption" color="text.secondary" sx={{ display: 'block', px: 0.5 }}>
              教員・職員の方も、このページからログインできます。
            </Typography>
            <Typography variant="caption" color="text.secondary" sx={{ display: 'block', px: 0.5 }}>
              企業の採用担当者の方は{' '}
              <Link href="/company-portal/sign-in" className="auth-link">
                企業ポータルのログイン
              </Link>
              へ
            </Typography>
          </Box>

          <Divider sx={{ my: 3 }} />
          <StudentThemeToggle />
        </CardContent>
      </Card>
    </Box>
  )
}

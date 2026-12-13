'use client'

import { useEffect, useState } from 'react'
import { Box, Button, Divider, TextField, Typography } from '@mui/material'
import SchoolOutlinedIcon from '@mui/icons-material/SchoolOutlined'
import { Alert } from '@/components/common/Alert'
import { samlStartUrl } from '@/lib/tenant'

interface SAMLLoginOption {
  school_id: number
  idp_display_name: string
}

/** Backend が /login?error= に付けて戻す、学校のアカウントでのログインの失敗の理由（SOCAIAGENT-858）。 */
const SAML_ERROR_MESSAGES: Record<string, string> = {
  saml_unavailable: 'この学校では、学校のアカウントでのログインを使えません。メールアドレスでログインしてください。',
  saml_no_account:
    '学校のアカウントでのログインはできましたが、このアカウントには、このシステムを使う登録がありません。別の学校のアカウントでログインしていないか確かめてください。まだ登録されていない場合は、先生に伝えてください。先生の場合、先生の権限は学校の管理者が承認してから使えます。',
  auth_failed: 'ログインできませんでした。もう一度お試しください。',
}

export function samlErrorMessage(code: string | null): string | null {
  return code && Object.hasOwn(SAML_ERROR_MESSAGES, code) ? SAML_ERROR_MESSAGES[code] : null
}

/** Backend のリクエスト ID（X-Request-ID）と同じ形だけを問い合わせ番号として出す。 */
const REF_ID_PATTERN = /^[A-Za-z0-9_-]{1,64}$/

/** 失敗の理由と、先生に伝える問い合わせ番号を出す。 */
export function SchoolLoginError({ code, refId }: { code: string | null; refId: string | null }) {
  const message = samlErrorMessage(code)
  if (!message) return null
  return (
    <Alert severity="error" sx={{ mb: 2 }}>
      {message}
      {refId && REF_ID_PATTERN.test(refId) && (
        <Box component="span" sx={{ display: 'block', mt: 1 }}>
          問い合わせ番号：{refId}（先生に伝えると、原因を調べられます）
        </Box>
      )}
    </Alert>
  )
}

function goToSchoolLogin(schoolId: number) {
  // 照合値を httpOnly Cookie に入れる自サイトの開始ルートを通してから、学校の IdP へ進む
  window.location.href = samlStartUrl(schoolId, window.location.hostname)
}

/**
 * 学校の URL（?school=）から来たとき、学校のアカウントでのログインを一番上に出す。
 * その学校で使えなければ何も出さない（ふつうのログイン画面のまま）。
 */
export function SchoolLoginPrimary({ schoolId }: { schoolId: number }) {
  const [option, setOption] = useState<SAMLLoginOption | null>(null)
  const [failed, setFailed] = useState(false)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    // 学校が変わったら、前の学校のボタンを先に消す
    setOption(null)
    setFailed(false)
    fetch(`/api/auth/saml/${schoolId}`, { cache: 'no-store', signal: controller.signal })
      .then(async (res) => {
        if (res.status === 404) return
        if (!res.ok) throw new Error(`status ${res.status}`)
        const data = (await res.json()) as SAMLLoginOption
        if (!controller.signal.aborted) setOption(data)
      })
      .catch(() => {
        if (!controller.signal.aborted) setFailed(true)
      })
    return () => controller.abort()
  }, [schoolId, attempt])

  if (failed) {
    return (
      <Alert
        severity="warning"
        role="alert"
        sx={{ mb: 3 }}
        action={
          <Button color="inherit" size="small" onClick={() => setAttempt((n) => n + 1)}>
            もう一度試す
          </Button>
        }
      >
        学校のアカウントでのログインを確かめられませんでした。もう一度試すか、下のメールアドレスでログインしてください。
      </Alert>
    )
  }
  if (!option) return null
  return (
    <Box sx={{ mb: 3 }}>
      <Button fullWidth size="large" variant="contained" startIcon={<SchoolOutlinedIcon />} onClick={() => goToSchoolLogin(option.school_id)}>
        学校のアカウントでログイン
      </Button>
      <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>
        {option.idp_display_name ? `学校の${option.idp_display_name}の画面に移ります。` : '学校のログイン画面に移ります。'}
        ふだん学校のパソコンやメールに使っている ID とパスワードを入れてください。
      </Typography>
      <Divider sx={{ mt: 3 }}>学校のアカウントが無い人</Divider>
    </Box>
  )
}

/**
 * 共通の入口で、学校のメールアドレスから学校を探して、学校のアカウントでのログインへ進む。
 */
export function SchoolLoginByEmail() {
  const [open, setOpen] = useState(false)
  const [email, setEmail] = useState('')
  const [searching, setSearching] = useState(false)
  const [message, setMessage] = useState('')

  const search = async (e: React.FormEvent) => {
    e.preventDefault()
    setMessage('')
    setSearching(true)
    try {
      const res = await fetch(`/api/auth/saml/lookup?email=${encodeURIComponent(email.trim())}`, { cache: 'no-store' })
      if (res.ok) {
        const option = (await res.json()) as SAMLLoginOption
        goToSchoolLogin(option.school_id)
        return
      }
      setMessage(
        res.status === 404
          ? 'このメールアドレスの学校は、学校のアカウントでのログインに対応していません。メールアドレスとパスワード、または Google でログインしてください。'
          : '学校を探せませんでした。時間をおいてもう一度お試しください。'
      )
    } catch {
      setMessage('学校を探せませんでした。時間をおいてもう一度お試しください。')
    } finally {
      setSearching(false)
    }
  }

  if (!open) {
    return (
      <Button fullWidth variant="outlined" startIcon={<SchoolOutlinedIcon />} onClick={() => setOpen(true)}>
        学校のアカウントでログイン
      </Button>
    )
  }
  return (
    <Box component="form" onSubmit={search} sx={{ display: 'flex', flexDirection: 'column', gap: 1 }}>
      <TextField
        fullWidth
        autoFocus
        label="学校のメールアドレス"
        type="email"
        value={email}
        onChange={(e) => setEmail(e.target.value)}
        helperText="「@」より後ろから学校を探し、その学校のログイン画面に移ります"
        required
      />
      {message && <Alert severity="info">{message}</Alert>}
      <Button type="submit" fullWidth variant="contained" disabled={searching || email.trim() === ''}>
        {searching ? '学校を探しています' : '次へ'}
      </Button>
    </Box>
  )
}

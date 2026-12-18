'use client'

import { ErrorAlert } from '@/components/common/ErrorAlert'
import { useState } from 'react'
import NextLink from 'next/link'
import { Box, Button, Container, Link, MenuItem, Stack, TextField, Typography } from '@mui/material'
import { Alert } from '@/components/common/Alert'
import { BackButton } from '@/components/common/BackButton'

// 種別と上限は Backend（internal/controllers/contact）と揃える。
const CATEGORIES = [
  { value: 'general', label: '一般の問い合わせ' },
  { value: 'disclosure', label: '個人情報の開示請求' },
  { value: 'deletion', label: '削除依頼' },
  { value: 'other', label: 'その他' },
] as const

const NAME_MAX = 100
const BODY_MAX = 5000
const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

// 文字数はコードポイントで数える（Backend の utf8.RuneCountInString と同じ。絵文字も1文字）。
// string.length（UTF-16）や maxLength 属性だと、絵文字1つを2文字と数えてしまう。
const charCount = (s: string) => Array.from(s).length

type Form = { category: string; name: string; email: string; body: string }
type Field = keyof Form
type FieldErrors = Partial<Record<Field, string>>

function validate(form: Form): FieldErrors {
  const errors: FieldErrors = {}
  if (!CATEGORIES.some((c) => c.value === form.category)) errors.category = 'お問い合わせの種別を選んでください'
  const name = form.name.trim()
  if (!name) errors.name = 'お名前を入力してください'
  else if (charCount(name) > NAME_MAX) errors.name = `お名前は${NAME_MAX}文字以内で入力してください`
  const email = form.email.trim()
  if (!email) errors.email = '返信先のメールアドレスを入力してください'
  else if (!EMAIL_PATTERN.test(email)) errors.email = 'メールアドレスの形式を確認してください'
  const body = form.body.trim()
  if (!body) errors.body = 'お問い合わせ内容を入力してください'
  else if (charCount(body) > BODY_MAX) errors.body = `お問い合わせ内容は${BODY_MAX}文字以内で入力してください`
  return errors
}

type ContactErrorBody = { error?: unknown; detail?: unknown }

async function errorMessage(res: Response): Promise<string> {
  if (res.status === 429) return '送信回数の上限に達しました。しばらく時間をおいてから、もう一度お試しください。'
  let data: ContactErrorBody = {}
  try {
    data = ((await res.json()) ?? {}) as ContactErrorBody
  } catch {
    // 本文が JSON でなければ一般の文言にする
  }
  // 400 は Backend が入力の問題を利用者向けの文で返す（BFF が detail に入れる）
  if (res.status === 400 && typeof data.detail === 'string' && data.detail.length <= 200) return data.detail
  return '送信できませんでした。通信状態を確認して、もう一度お試しください。'
}

export default function ContactPageContent() {
  const [form, setForm] = useState<Form>({ category: '', name: '', email: '', body: '' })
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({})
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)
  const [receiptId, setReceiptId] = useState<number | null>(null)

  const update = (field: Field) => (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => {
    setForm((prev) => ({ ...prev, [field]: e.target.value }))
    setFieldErrors((prev) => ({ ...prev, [field]: undefined }))
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (loading) return
    const errors = validate(form)
    setFieldErrors(errors)
    setSubmitError(null)
    if (Object.keys(errors).length > 0) return

    setLoading(true)
    try {
      const res = await fetch('/api/contact', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          category: form.category,
          name: form.name.trim(),
          email: form.email.trim(),
          body: form.body.trim(),
        }),
      })
      if (!res.ok) {
        setSubmitError(await errorMessage(res))
        return
      }
      const data = (await res.json()) as { id?: unknown }
      setReceiptId(typeof data.id === 'number' ? data.id : 0)
    } catch {
      setSubmitError('送信できませんでした。通信状態を確認して、もう一度お試しください。')
    } finally {
      setLoading(false)
    }
  }

  return (
    <Container maxWidth="sm" sx={{ py: { xs: 3, sm: 6 } }}>
      <BackButton />
      <Typography variant="h4" component="h1" fontWeight="bold" gutterBottom>
        お問い合わせ
      </Typography>

      {receiptId !== null ? (
        // 送信の結果として後から差し込む通知なので role="alert" を明示する（#2217）
        <Alert severity="success" role="alert" sx={{ mt: 2 }}>
          <Typography fontWeight="bold">お問い合わせを受け付けました。</Typography>
          {receiptId > 0 && <Typography>受付番号: {receiptId}</Typography>}
          <Typography variant="body2" sx={{ mt: 1 }}>
            内容を確認のうえ、入力いただいたメールアドレスへ返信します。返信までお時間をいただく場合があります。
          </Typography>
          <Link component={NextLink} href="/privacy" sx={{ display: 'inline-block', mt: 1 }}>
            プライバシーポリシーへ戻る
          </Link>
        </Alert>
      ) : (
        <>
          <Typography variant="body1" color="text.secondary" sx={{ mb: 3 }}>
            サービスについてのご質問のほか、個人情報の開示請求・削除依頼もこちらから受け付けます。
            返信は入力いただいたメールアドレスへお送りします。
          </Typography>

          <Box component="form" noValidate onSubmit={handleSubmit}>
            <Stack spacing={2.5}>
              <TextField
                select
                required
                label="お問い合わせの種別"
                value={form.category}
                onChange={update('category')}
                error={Boolean(fieldErrors.category)}
                helperText={fieldErrors.category}
              >
                {CATEGORIES.map((c) => (
                  <MenuItem key={c.value} value={c.value}>
                    {c.label}
                  </MenuItem>
                ))}
              </TextField>
              <TextField
                required
                label="お名前"
                autoComplete="name"
                value={form.name}
                onChange={update('name')}
                error={Boolean(fieldErrors.name)}
                helperText={fieldErrors.name}
              />
              <TextField
                required
                type="email"
                label="返信先メールアドレス"
                autoComplete="email"
                value={form.email}
                onChange={update('email')}
                error={Boolean(fieldErrors.email)}
                helperText={fieldErrors.email}
              />
              <TextField
                required
                multiline
                minRows={6}
                label="お問い合わせ内容"
                value={form.body}
                onChange={update('body')}
                error={Boolean(fieldErrors.body)}
                helperText={fieldErrors.body ?? `${charCount(form.body)} / ${BODY_MAX}文字`}
              />

              {submitError && (
                <ErrorAlert error={submitError} role="alert" sx={{ mb: 0 }} onClose={() => setSubmitError('')} />
              )}

              <Button type="submit" variant="contained" size="large" disabled={loading}>
                {loading ? '送信中…' : '送信する'}
              </Button>
              <Typography variant="caption" color="text.secondary">
                送信いただいた内容は、お問い合わせへの対応にのみ使います。詳しくは
                <Link component={NextLink} href="/privacy">
                  プライバシーポリシー
                </Link>
                をご確認ください。
              </Typography>
            </Stack>
          </Box>
        </>
      )}
    </Container>
  )
}

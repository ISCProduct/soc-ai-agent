'use client'

import { useState } from 'react'
import { Box, Button, Card, CardContent, Stack, TextField, Typography } from '@mui/material'
import { authService } from '@/lib/auth'
import { Alert } from '@/components/common/Alert'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'

/** 改行・カンマ・空白で区切ったドメインを、小文字・重複なしの一覧にする（Backend も同じようにそろえる）。 */
export function parseDomains(text: string): string[] {
  const out: string[] = []
  for (const d of text.split(/[\s,]+/)) {
    const v = d.trim().toLowerCase()
    if (v && !out.includes(v)) out.push(v)
  }
  return out
}

/**
 * 学園のメールのドメイン（システム管理者のみ。SOCAIAGENT-987）。
 * ログイン・新規登録のとき、メールのドメインからこの学園を判別する。同じドメインは1つの学園にしか設定できない。
 */
export function OrganizationEmailDomainsSection({ organizationId, initial }: { organizationId: string; initial: string[] }) {
  const [domains, setDomains] = useState(initial.join('\n'))
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)

  const save = async () => {
    setError('')
    setSaved(false)
    setSaving(true)
    try {
      const res = await fetch(`/api/admin/organizations/${organizationId}`, {
        method: 'PUT',
        headers: { ...authService.getAdminFetchHeaders(), 'Content-Type': 'application/json' },
        body: JSON.stringify({ email_domains: parseDomains(domains) }),
      })
      const data = (await res.json().catch(() => null)) as { email_domains?: string[]; error?: string } | null
      if (!res.ok) {
        setError(data?.error || 'メールのドメインを保存できませんでした')
        return
      }
      setDomains((data?.email_domains ?? []).join('\n'))
      setSaved(true)
    } catch {
      setError('メールのドメインを保存できませんでした。時間をおいてもう一度お試しください。')
    } finally {
      setSaving(false)
    }
  }

  return (
    <Card elevation={0} sx={{ border: '1px solid', borderColor: 'divider', borderRadius: 1 }}>
      <CardContent sx={{ p: { xs: 2, sm: 3 } }}>
        <Typography component="h2" variant="h6" fontWeight={700} sx={{ mb: 1 }}>
          メールのドメイン
        </Typography>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
          学生がこのドメインのメールアドレスでログイン・新規登録すると、この学園に結び付きます。
          同じドメインは1つの学園にしか設定できません。保存すると、既定の組織にいるこのドメインの利用者は次のログインでこの学園に移ります。
        </Typography>
        <Stack spacing={2} sx={{ maxWidth: ADMIN_PAGE_WIDTH.form }}>
          <TextField
            label="メールのドメイン（複数可）"
            value={domains}
            onChange={(e) => setDomains(e.target.value)}
            multiline
            minRows={2}
            helperText="1行に1つ（例: example.ac.jp）。サブドメインは別のドメインとして入れてください"
            slotProps={{ htmlInput: { spellCheck: false, autoComplete: 'off' } }}
          />
          <ErrorAlert error={error} sx={{ mb: 0 }} />
          {saved && <Alert severity="success">保存しました</Alert>}
          <Box>
            <Button variant="contained" onClick={save} disabled={saving}>
              {saving ? '保存しています' : 'メールのドメインを保存'}
            </Button>
          </Box>
        </Stack>
      </CardContent>
    </Card>
  )
}

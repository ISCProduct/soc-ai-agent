'use client'

import { useState } from 'react'
import { Box, Button, Card, CardContent, MenuItem, Stack, TextField, Typography } from '@mui/material'
import ContentCopyIcon from '@mui/icons-material/ContentCopy'
import { authService } from '@/lib/auth'
import { Alert } from '@/components/common/Alert'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'

export type OrganizationLoginMethod = 'none' | 'microsoft' | 'saml'

/** 学園のログインの設定（GET/PUT /api/admin/organizations/:id の一部。SOCAIAGENT-985）。 */
export interface OrganizationLoginSettings {
  login_method: OrganizationLoginMethod
  email_domains: string[]
  entra_tenant_id: string | null
  microsoft_admin_consent_url?: string
}

/** 改行・カンマ・空白で区切ったドメインを、小文字・重複なしの一覧にする（Backend も同じようにそろえる）。 */
function parseDomains(text: string): string[] {
  const out: string[] = []
  for (const d of text.split(/[\s,]+/)) {
    const v = d.trim().toLowerCase()
    if (v && !out.includes(v)) out.push(v)
  }
  return out
}

/**
 * 学校のアカウントでのログインの設定（システム管理者のみ）。
 * 「学校のメールアドレス」欄は、ここで設定したドメインから学園を引き、方式（Microsoft / SAML）に振り分ける。
 */
export function OrganizationLoginSettingsSection({ organizationId, initial }: { organizationId: string; initial: OrganizationLoginSettings }) {
  const [method, setMethod] = useState<OrganizationLoginMethod>(initial.login_method)
  const [domains, setDomains] = useState(initial.email_domains.join('\n'))
  const [tenantId, setTenantId] = useState(initial.entra_tenant_id ?? '')
  const [consentURL, setConsentURL] = useState(initial.microsoft_admin_consent_url ?? '')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)
  const [copyState, setCopyState] = useState<'' | 'copied' | 'failed'>('')

  const save = async () => {
    setError('')
    setSaved(false)
    setSaving(true)
    try {
      const res = await fetch(`/api/admin/organizations/${organizationId}`, {
        method: 'PUT',
        headers: { ...authService.getAdminFetchHeaders(), 'Content-Type': 'application/json' },
        body: JSON.stringify({ login_method: method, email_domains: parseDomains(domains), entra_tenant_id: tenantId.trim() }),
      })
      const data = (await res.json().catch(() => null)) as (Partial<OrganizationLoginSettings> & { error?: string }) | null
      if (!res.ok) {
        setError(data?.error || 'ログインの設定を保存できませんでした')
        return
      }
      setDomains((data?.email_domains ?? []).join('\n'))
      setTenantId(data?.entra_tenant_id ?? '')
      setConsentURL(data?.microsoft_admin_consent_url ?? '')
      setSaved(true)
    } catch {
      setError('ログインの設定を保存できませんでした。時間をおいてもう一度お試しください。')
    } finally {
      setSaving(false)
    }
  }

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(consentURL)
      setCopyState('copied')
    } catch {
      setCopyState('failed')
    }
  }

  return (
    <Card elevation={0} sx={{ border: '1px solid', borderColor: 'divider', borderRadius: 1 }}>
      <CardContent sx={{ p: { xs: 2, sm: 3 } }}>
        <Typography component="h2" variant="h6" fontWeight={700} sx={{ mb: 1 }}>
          学校のアカウントでのログイン
        </Typography>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
          ログイン画面の「学校のメールアドレス」欄に入れたアドレスのドメインから学園を探し、ここで選んだ方式に振り分けます。
          同じドメインは1つの学園・1つの方式にしか設定できません。
        </Typography>
        <Stack spacing={2} sx={{ maxWidth: ADMIN_PAGE_WIDTH.form }}>
          <TextField select label="ログイン方式" value={method} onChange={(e) => setMethod(e.target.value as OrganizationLoginMethod)}>
            <MenuItem value="none">なし（学校のアカウントでのログインを使わない）</MenuItem>
            <MenuItem value="microsoft">Microsoft（学校の Microsoft アカウント）</MenuItem>
            <MenuItem value="saml">SAML（学校ごとの SAML の設定を使う）</MenuItem>
          </TextField>
          <TextField
            label="メールのドメイン（複数可）"
            value={domains}
            onChange={(e) => setDomains(e.target.value)}
            multiline
            minRows={2}
            helperText="1行に1つ（例: example.ac.jp）。サブドメインは別のドメインとして入れてください"
          />
          <TextField
            label="Entra のテナント ID"
            value={tenantId}
            onChange={(e) => setTenantId(e.target.value)}
            helperText="Microsoft のとき必須。学校の Entra のテナント ID（GUID）。この組織のアカウントだけを受け入れます"
            slotProps={{ htmlInput: { spellCheck: false, autoComplete: 'off' } }}
          />
          <ErrorAlert error={error} sx={{ mb: 0 }} />
          {saved && <Alert severity="success">保存しました</Alert>}
          <Box>
            <Button variant="contained" onClick={save} disabled={saving}>
              {saving ? '保存しています' : 'ログインの設定を保存'}
            </Button>
          </Box>
          {method === 'microsoft' && consentURL && (
            <Box>
              <Typography component="h3" variant="subtitle2" fontWeight={700} sx={{ mb: 0.5 }}>
                学校の管理者に渡す「組織全体の同意」の URL
              </Typography>
              <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
                学校の Entra で学生が自分で同意できない設定のときだけ、学校の Entra の管理者にこの URL を開いて同意してもらいます。
              </Typography>
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} alignItems={{ sm: 'center' }}>
                <TextField
                  value={consentURL}
                  fullWidth
                  size="small"
                  slotProps={{ htmlInput: { readOnly: true, 'aria-label': '組織全体の同意の URL' } }}
                />
                <Button variant="outlined" startIcon={<ContentCopyIcon />} onClick={copy} sx={{ flexShrink: 0 }}>
                  同意の URL をコピー
                </Button>
              </Stack>
              {copyState === 'copied' && (
                <Typography variant="body2" role="status" sx={{ mt: 1 }}>
                  コピーしました
                </Typography>
              )}
              {copyState === 'failed' && (
                <Typography variant="body2" role="status" color="error" sx={{ mt: 1 }}>
                  コピーできませんでした。URL を選んで手でコピーしてください。
                </Typography>
              )}
            </Box>
          )}
        </Stack>
      </CardContent>
    </Card>
  )
}

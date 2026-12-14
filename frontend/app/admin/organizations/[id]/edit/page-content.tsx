'use client'

import { useEffect, useState } from 'react'
import { useParams, useRouter } from 'next/navigation'
import {
  Box,
  Button,
  Card,
  CardContent,
  CircularProgress,
  MenuItem,
  Stack,
  TextField,
  Typography,
} from '@mui/material'
import { authService } from '@/lib/auth'
import { useRequirePlatformAdmin } from '@/lib/admin/use-require-platform-admin'
import { AdminPageHeader } from '@/components/admin/AdminPageHeader'
import { OrganizationSchoolsSection } from '@/components/admin/OrganizationSchoolsSection'
import {
  OrganizationLoginSettingsSection,
  type OrganizationLoginSettings,
} from '@/components/admin/OrganizationLoginSettingsSection'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'
import { ErrorAlert } from '@/components/common/ErrorAlert'

export default function PageContent() {
  const platformReady = useRequirePlatformAdmin()
  const router = useRouter()
  const { id } = useParams<{ id: string }>()

  useEffect(() => {
    const user = authService.getStoredUser()
    if (!user?.is_admin) window.location.href = '/'
  }, [])

  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const [name, setName] = useState('')
  // 学校の欄に出す学園名。編集中の入力ではなく、読み込んだ（保存済みの）名前を使う
  const [savedName, setSavedName] = useState('')
  const [slug, setSlug] = useState('')
  const [status, setStatus] = useState('active')
  const [plan, setPlan] = useState('free')
  const [contractStartDate, setContractStartDate] = useState('')
  const [contractEndDate, setContractEndDate] = useState('')
  // 学校のアカウントでのログインの設定（SOCAIAGENT-985）。読み込んだ値を欄の初期値にする
  const [loginSettings, setLoginSettings] = useState<OrganizationLoginSettings | null>(null)

  useEffect(() => {
    if (!id || !platformReady) return
    fetch(`/api/admin/organizations/${id}`, { headers: authService.getAdminFetchHeaders() })
      .then(async (r) => {
        const org = await r.json()
        if (!r.ok || !org?.id) {
          setError(org?.error || '学園情報の取得に失敗しました')
          setLoading(false)
          return
        }
        setName(org.name || '')
        setSavedName(org.name || '')
        setSlug(org.slug || '')
        setStatus(org.status || 'active')
        setPlan(org.plan || 'free')
        setContractStartDate(org.contract_start_date ? org.contract_start_date.slice(0, 10) : '')
        setContractEndDate(org.contract_end_date ? org.contract_end_date.slice(0, 10) : '')
        setLoginSettings({
          login_method: org.login_method || 'none',
          email_domains: Array.isArray(org.email_domains) ? org.email_domains : [],
          entra_tenant_id: org.entra_tenant_id ?? null,
          microsoft_admin_consent_url: org.microsoft_admin_consent_url,
        })
        setLoading(false)
      })
      .catch(() => {
        setError('学園情報の取得に失敗しました')
        setLoading(false)
      })
  }, [id, platformReady])

  if (!platformReady) return null

  const handleUpdate = async () => {
    setError('')
    try {
      const res = await fetch(`/api/admin/organizations/${id}`, {
        method: 'PUT',
        headers: { ...authService.getAdminFetchHeaders(), 'Content-Type': 'application/json' },
        body: JSON.stringify({
          name,
          status,
          plan,
          contract_start_date: contractStartDate,
          contract_end_date: contractEndDate,
        }),
      })
      const data = await res.json()
      if (!res.ok) {
        setError(data?.error || '更新に失敗しました')
        return
      }
      router.push('/admin/organizations')
    } catch {
      setError('更新に失敗しました')
    }
  }

  if (loading) {
    return (
      <PageContainer maxWidth={ADMIN_PAGE_WIDTH.form}>
        <Box sx={{ display: 'flex', justifyContent: 'center', py: 4 }}>
          <CircularProgress />
        </Box>
      </PageContainer>
    )
  }

  return (
    <PageContainer maxWidth={ADMIN_PAGE_WIDTH.standard}>
      <AdminPageHeader title="学園(組織)の編集" backHref="/admin/organizations" backAriaLabel="一覧に戻る" />
      <Stack spacing={3}>
        <Card elevation={0} sx={{ border: '1px solid', borderColor: 'divider', borderRadius: 1 }}>
          <CardContent sx={{ p: { xs: 2, sm: 3 } }}>
            <Typography component="h2" variant="h6" fontWeight={700} sx={{ mb: 2 }}>
              学園の情報
            </Typography>
            <ErrorAlert error={error} />
            <Stack spacing={2} sx={{ maxWidth: ADMIN_PAGE_WIDTH.form }}>
              <TextField label="学園名" value={name} onChange={(e) => setName(e.target.value)} required />
              <TextField
                label="サブドメイン (slug)"
                value={slug}
                disabled
                helperText="サブドメインは登録後に変更できません"
              />
              <TextField select label="状態" value={status} onChange={(e) => setStatus(e.target.value)}>
                <MenuItem value="active">有効</MenuItem>
                <MenuItem value="disabled">無効</MenuItem>
              </TextField>
              <TextField select label="契約プラン" value={plan} onChange={(e) => setPlan(e.target.value)}>
                <MenuItem value="free">Free</MenuItem>
                <MenuItem value="standard">Standard</MenuItem>
                <MenuItem value="pro">Pro</MenuItem>
              </TextField>
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                <TextField
                  label="契約開始日"
                  type="date"
                  value={contractStartDate}
                  onChange={(e) => setContractStartDate(e.target.value)}
                  slotProps={{ inputLabel: { shrink: true } }}
                  fullWidth
                />
                <TextField
                  label="契約終了日"
                  type="date"
                  value={contractEndDate}
                  onChange={(e) => setContractEndDate(e.target.value)}
                  slotProps={{ inputLabel: { shrink: true } }}
                  fullWidth
                />
              </Stack>
              <Typography variant="caption" color="text.secondary">
                日付欄を空にすると契約期間の設定を解除します。
              </Typography>
              <Button variant="contained" onClick={handleUpdate} disabled={!name}>
                更新する
              </Button>
            </Stack>
          </CardContent>
        </Card>
        {loginSettings && <OrganizationLoginSettingsSection organizationId={id} initial={loginSettings} />}
        {/* 学園の読み込みに失敗したときは、学校の欄も出さない（学園が無い可能性がある） */}
        {savedName && <OrganizationSchoolsSection organizationId={id} organizationName={savedName} />}
      </Stack>
    </PageContainer>
  )
}

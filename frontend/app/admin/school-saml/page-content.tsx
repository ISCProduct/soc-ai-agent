'use client'

import { useEffect, useRef, useState } from 'react'
import { useRouter } from 'next/navigation'
import { Alert, Box, Button, MenuItem, Stack, TextField, Typography } from '@mui/material'
import { authService } from '@/lib/auth'
import { getAdminSchoolAccess, type AdminSchool } from '@/lib/admin/school-access'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'
import { AdminPageHeader } from '@/components/admin/AdminPageHeader'
import { AdminPanel, AdminPanelBody } from '@/components/admin/AdminPanel'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { ListSkeleton } from '@/components/common/ListSkeleton'
import { samlStartUrl } from '@/lib/tenant'

type SAMLStatus = 'disabled' | 'testing' | 'enabled'

type SAMLConfigForm = {
  status: SAMLStatus
  idp_metadata_xml: string
  idp_display_name: string
  attr_email: string
  attr_name: string
  attr_affiliation: string
  student_values: string
  allowed_email_domains: string
}

type SAMLConfigResponse = SAMLConfigForm & {
  sp: { entity_id: string; acs_url: string; metadata_url: string }
}

const STATUS_OPTIONS: { value: SAMLStatus; label: string }[] = [
  { value: 'disabled', label: '使わない' },
  { value: 'testing', label: 'テスト中（テストログインだけ。ログイン画面には出さない）' },
  { value: 'enabled', label: '有効（ログイン画面に「学校のアカウントでログイン」を出す）' },
]

const EMPTY_FORM: SAMLConfigForm = {
  status: 'disabled',
  idp_metadata_xml: '',
  idp_display_name: '',
  attr_email: '',
  attr_name: '',
  attr_affiliation: '',
  student_values: 'student',
  allowed_email_domains: '',
}

function toForm(data: SAMLConfigResponse): SAMLConfigForm {
  return {
    status: data.status,
    idp_metadata_xml: data.idp_metadata_xml ?? '',
    idp_display_name: data.idp_display_name ?? '',
    attr_email: data.attr_email ?? '',
    attr_name: data.attr_name ?? '',
    attr_affiliation: data.attr_affiliation ?? '',
    student_values: data.student_values || 'student',
    allowed_email_domains: data.allowed_email_domains ?? '',
  }
}

/** 学校の情報システム担当に渡す値を1行で見せ、コピーできるようにする。 */
function CopyRow({ label, value }: { label: string; value: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} alignItems={{ sm: 'center' }}>
      <Typography variant="body2" sx={{ minWidth: 200, fontWeight: 'bold' }}>
        {label}
      </Typography>
      <Typography variant="body2" sx={{ flex: 1, fontFamily: 'monospace', wordBreak: 'break-all' }}>
        {value}
      </Typography>
      <Button
        variant="outlined"
        onClick={() => {
          void navigator.clipboard.writeText(value).then(() => setCopied(true))
        }}
      >
        {copied ? 'コピーしました' : 'コピー'}
      </Button>
    </Stack>
  )
}

/**
 * 学校のアカウントでのログイン（SAML）の設定（SOCAIAGENT-858）。
 * システム管理者は全校、学校の管理者（is_admin）は担当校だけを設定できる。職員（staff）は /admin へ戻す。
 * 許すメールのドメインはシステム管理者だけが変えられる（API 側も 403 にする。ここは UX の防御）。
 * ① 学校の情報システム担当に渡す情報 → ② 学校の IdP を登録する → ③ 試してから有効にする、の順に並べる。
 */
export default function PageContent() {
  const router = useRouter()
  const [ready, setReady] = useState(false)
  // true は担当校に絞られた学校の管理者。許すドメインを変えられない
  const [restricted, setRestricted] = useState(true)
  const [schools, setSchools] = useState<AdminSchool[]>([])
  const [schoolId, setSchoolId] = useState<number | null>(null)
  const [form, setForm] = useState<SAMLConfigForm>(EMPTY_FORM)
  const [savedStatus, setSavedStatus] = useState<SAMLStatus>('disabled')
  const [sp, setSp] = useState<SAMLConfigResponse['sp'] | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState('')
  // 非同期の結果（ファイルの読み取り）を、始めたときの学校のまま反映するために持つ
  const schoolIdRef = useRef<number | null>(null)
  schoolIdRef.current = schoolId

  useEffect(() => {
    // 職員（is_admin でない）は設定できない。API も 403 を返す
    if (!authService.getStoredUser()?.is_admin) {
      router.replace('/admin')
      return
    }
    let cancelled = false
    getAdminSchoolAccess()
      .then((access) => {
        if (cancelled) return
        setRestricted(access.restricted)
        setReady(true)
        setSchools(access.schools)
        setSchoolId(access.schools[0]?.id ?? null)
        if (access.schools.length === 0) setLoading(false)
      })
      .catch(() => {
        if (!cancelled) {
          setReady(true)
          setError('学校の一覧を読み込めませんでした。再読み込みしてください')
          setLoading(false)
        }
      })
    return () => {
      cancelled = true
    }
  }, [router])

  useEffect(() => {
    if (schoolId == null) return
    let cancelled = false
    // 切り替え中に前の学校の設定が残ったまま保存できないよう、読み込み中に戻す
    setLoading(true)
    setError('')
    setSaved('')
    // 読み込みに失敗しても前の学校の設定を表示・保存しないよう、取得済みの値を捨てる
    setForm(EMPTY_FORM)
    setSp(null)
    fetch(`/api/admin/schools/${schoolId}/saml`, { headers: authService.getAdminFetchHeaders() })
      .then(async (res) => {
        if (!res.ok) throw new Error('failed')
        const data = (await res.json()) as SAMLConfigResponse
        if (cancelled) return
        setForm(toForm(data))
        setSavedStatus(data.status)
        setSp(data.sp)
      })
      .catch(() => {
        if (!cancelled) setError('この学校の設定を読み込めませんでした。再読み込みしてください')
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [schoolId])

  const set = (key: keyof SAMLConfigForm) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setForm((prev) => ({ ...prev, [key]: e.target.value }))

  const loadMetadataFile = async (file: File | undefined) => {
    if (!file || schoolId == null) return
    const startedFor = schoolId
    const text = await file.text()
    // 読み取り中に学校を切り替えたら、別の学校の欄に入れない
    if (schoolIdRef.current !== startedFor) return
    setForm((prev) => ({ ...prev, idp_metadata_xml: text }))
  }

  const save = async () => {
    if (schoolId == null) return
    setSaving(true)
    setError('')
    setSaved('')
    try {
      const res = await fetch(`/api/admin/schools/${schoolId}/saml`, {
        method: 'PUT',
        headers: { ...authService.getAdminFetchHeaders(), 'Content-Type': 'application/json' },
        body: JSON.stringify(form),
      })
      const data = await res.json().catch(() => ({}))
      if (!res.ok) {
        setError(typeof data?.error === 'string' ? data.error : '保存できませんでした')
        return
      }
      const config = data as SAMLConfigResponse
      setForm(toForm(config))
      setSavedStatus(config.status)
      setSaved(
        config.status === 'enabled'
          ? '保存しました。学校の URL のログイン画面に「学校のアカウントでログイン」が出ます。'
          : config.status === 'testing'
            ? '保存しました。「テストログイン」で、受け取る属性を確かめてください。'
            : '保存しました。'
      )
    } catch {
      setError('保存できませんでした。通信状況を確かめてください')
    } finally {
      setSaving(false)
    }
  }

  if (!ready) return null

  const canTest = savedStatus !== 'disabled' && schoolId != null

  return (
    <PageContainer maxWidth={ADMIN_PAGE_WIDTH.standard}>
      <AdminPageHeader
        title="学校のアカウントでのログイン（SAML）"
        description="学校の情報システム担当と一緒に設定します。学校ごとに IdP が違ってもかまいません。"
        backHref="/admin"
      />

      {schools.length > 1 && (
        <TextField
          select
          label="学校"
          value={schoolId ?? ''}
          onChange={(e) => setSchoolId(Number(e.target.value))}
          // 保存の応答が別の学校の欄を上書きしないよう、保存中は切り替えさせない
          disabled={saving}
          sx={{ mb: 3, minWidth: 280 }}
        >
          {schools.map((s) => (
            <MenuItem key={s.id} value={s.id}>
              {s.name}
            </MenuItem>
          ))}
        </TextField>
      )}

      <ErrorAlert error={error} />
      {loading && <ListSkeleton rows={3} label="学校の設定を読み込み中" />}
      {!loading && schools.length === 0 && !error && (
        <Typography variant="body2">
          {restricted
            ? '担当している学校がありません。システム管理者に、担当校の割り当てを依頼してください。'
            : '学校がまだ登録されていません。先に学園と学校を登録してください。'}
        </Typography>
      )}

      {!loading && schoolId != null && sp && (
        <Stack spacing={3}>
          <AdminPanel title="① 学校の情報システム担当に渡す情報">
            <AdminPanelBody>
              <Stack spacing={2}>
                <Typography variant="body2" color="text.secondary">
                  学校の IdP（Entra ID・Shibboleth など）に、このシステムを登録してもらいます。メタデータを渡すのが一番簡単です。
                </Typography>
                <CopyRow label="エンティティID" value={sp.entity_id} />
                <CopyRow label="ACS URL（ログイン後に戻る先）" value={sp.acs_url} />
                <Box>
                  <Button variant="outlined" href={sp.metadata_url} target="_blank" rel="noopener noreferrer">
                    SP メタデータ（XML）を開く
                  </Button>
                </Box>
                <Typography variant="body2" color="text.secondary">
                  送ってほしい属性：メールアドレス（必須）・氏名・区分（学生／教職員）。属性は少ないほど安全です。
                </Typography>
              </Stack>
            </AdminPanelBody>
          </AdminPanel>

          <AdminPanel title="② 学校の IdP を登録し、属性を対応づける">
            <AdminPanelBody>
              <Stack spacing={2}>
                <Box>
                  <Button variant="outlined" component="label">
                    IdP のメタデータのファイルを選ぶ
                    <input hidden type="file" accept=".xml,application/xml,text/xml" onChange={(e) => void loadMetadataFile(e.target.files?.[0])} />
                  </Button>
                </Box>
                <TextField
                  label="IdP のメタデータ（XML）"
                  value={form.idp_metadata_xml}
                  onChange={set('idp_metadata_xml')}
                  multiline
                  minRows={4}
                  maxRows={12}
                  fullWidth
                  slotProps={{ htmlInput: { style: { fontFamily: 'monospace', fontSize: 12 } } }}
                />
                <TextField
                  label="IdP の名前（ログイン画面に出す）"
                  placeholder="例：Microsoft アカウント"
                  value={form.idp_display_name}
                  onChange={set('idp_display_name')}
                  fullWidth
                />
                <TextField
                  label="ログインを許すメールのドメイン（カンマ区切り）"
                  placeholder="例：st.example.ac.jp, example.ac.jp"
                  helperText={
                    restricted
                      ? 'ドメインはシステム管理者だけが変更できます。変更したいときはシステム管理者に依頼してください'
                      : '空のままでは誰もログインできません。その学校が持っているドメインか確かめてから登録してください'
                  }
                  value={form.allowed_email_domains}
                  onChange={set('allowed_email_domains')}
                  disabled={restricted}
                  fullWidth
                />
                <Typography variant="subtitle2">属性の名前（空ならよく使われる名前を順に探します）</Typography>
                <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                  <TextField label="メールアドレス" value={form.attr_email} onChange={set('attr_email')} fullWidth />
                  <TextField label="氏名" value={form.attr_name} onChange={set('attr_name')} fullWidth />
                </Stack>
                <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                  <TextField label="区分（学生／教職員）" value={form.attr_affiliation} onChange={set('attr_affiliation')} fullWidth />
                  <TextField
                    label="学生とみなす区分の値（カンマ区切り）"
                    value={form.student_values}
                    onChange={set('student_values')}
                    fullWidth
                  />
                </Stack>
                <Typography variant="body2" color="text.secondary">
                  教職員として入った人には、アカウントを自動で作りません。先生の権限は、学校の管理者が「ユーザー管理」で付けてから使えます。
                </Typography>
              </Stack>
            </AdminPanelBody>
          </AdminPanel>

          <AdminPanel title="③ 試してから有効にする">
            <AdminPanelBody>
              <Stack spacing={2}>
                <Typography variant="body2" color="text.secondary">
                  まず「テスト中」で保存し、テストログインで属性を確かめます。うまくいったら「有効」にします。止めるときは「使わない」にすると、すぐ元に戻ります。
                </Typography>
                <TextField select label="状態" value={form.status} onChange={set('status')} sx={{ maxWidth: 560 }}>
                  {STATUS_OPTIONS.map((o) => (
                    <MenuItem key={o.value} value={o.value}>
                      {o.label}
                    </MenuItem>
                  ))}
                </TextField>
                <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                  <Button variant="contained" onClick={() => void save()} disabled={saving}>
                    {saving ? '保存しています' : 'この設定で保存する'}
                  </Button>
                  <Button
                    variant="outlined"
                    disabled={!canTest}
                    onClick={() => window.open(samlStartUrl(schoolId, window.location.hostname, true), '_blank', 'noopener')}
                  >
                    テストログイン（別のタブで開く）
                  </Button>
                </Stack>
                {!canTest && (
                  <Typography variant="body2" color="text.secondary">
                    テストログインは「テスト中」か「有効」で保存すると使えます。
                  </Typography>
                )}
                {saved && <Alert severity="success">{saved}</Alert>}
              </Stack>
            </AdminPanelBody>
          </AdminPanel>
        </Stack>
      )}
    </PageContainer>
  )
}

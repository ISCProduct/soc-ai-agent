'use client'

import { useEffect, useState } from 'react'
import { useRouter } from 'next/navigation'
import {
  Button,
  LinearProgress,
  MenuItem,
  Stack,
  TextField,
} from '@mui/material'
import { authService } from '@/lib/auth'
import { useRequireAdminRole } from '@/app/admin/hooks/useRequireAdminRole'
import { adminFetchJson, toAdminErrorMessage } from '@/lib/admin/fetch'
import type { AdminSchoolAccess } from '@/lib/admin/school-access'
import { isListOrNull } from '../list-response'
import {
  GRADUATE_EMPLOYMENT_ERROR_OPTIONS,
  GRADUATE_EMPLOYMENT_SAVE_TIMEOUT_MS,
  NO_ASSIGNED_SCHOOL_MESSAGE,
} from '../error-options'
import { AdminFormContainer } from '@/components/admin/AdminFormContainer'
import { ErrorAlert } from '@/components/common/ErrorAlert'
import { SchoolFilterSelect } from '@/components/admin/SchoolFilterSelect'

type Company = { id: number; name: string }
type JobPosition = { id: number; title: string; company?: Company }

export default function PageContent() {
  const user = useRequireAdminRole('adminOrStaff')
  return user ? <AuthorizedPageContent /> : null
}

function AuthorizedPageContent() {
  const router = useRouter()

  const [companies, setCompanies] = useState<Company[]>([])
  const [jobPositions, setJobPositions] = useState<JobPosition[]>([])
  const [error, setError] = useState('')

  const [companyId, setCompanyId] = useState('')
  const [jobPositionId, setJobPositionId] = useState('')
  const [graduateName, setGraduateName] = useState('')
  const [graduationYear, setGraduationYear] = useState('')
  const [schoolName, setSchoolName] = useState('')
  // 担当校を持つ管理者(先生)が複数校を担当している場合、school_id 未指定だと 400 になる。
  // 1校のみなら Backend 側が自動で埋めるため、この選択は表示されない(#1157)
  const [schoolId, setSchoolId] = useState<number | undefined>(undefined)
  const [department, setDepartment] = useState('')
  const [hiredAt, setHiredAt] = useState('')
  const [note, setNote] = useState('')

  // 選択肢の読み込み。失敗時は理由を出して登録させない（空の選択肢のまま登録させないため。SOCAIAGENT-927）
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [reloadKey, setReloadKey] = useState(0)
  const [saving, setSaving] = useState(false)
  // 担当校の制限がある職員で担当校が0件だと school_id を決められず必ず 400 になるため、開いた時点で止める
  const [noAssignedSchool, setNoAssignedSchool] = useState(false)

  useEffect(() => {
    let cancelled = false
    const headers = authService.getAdminFetchHeaders()
    setLoading(true)
    setLoadError('')
    setNoAssignedSchool(false)
    // 片方が失敗しても取れた選択肢は反映し、失敗した理由を出して登録だけ止める。
    // 200 でも本文が空・形が違う応答は空の選択肢として受け入れず、読み込み失敗にする（SOCAIAGENT-927）
    const companiesError = '企業名を読み込めませんでした'
    const positionsError = '職種を読み込めませんでした'
    const accessError = '担当校の情報を読み込めませんでした'
    Promise.allSettled([
      adminFetchJson<Company[] | undefined>('/api/admin/companies/names', { headers }, companiesError),
      adminFetchJson<{ positions?: JobPosition[] } | undefined>('/api/admin/job-positions?limit=100', { headers }, positionsError),
      // getAdminSchoolAccess は失敗理由を捨てるため、サーバーの理由を出せるよう adminFetchJson で取る
      adminFetchJson<AdminSchoolAccess | undefined>('/api/admin/me/school-access', { headers }, accessError),
    ]).then(([companiesResult, positionsResult, accessResult]) => {
      if (cancelled) return
      const errors: string[] = []
      const fail = (r: PromiseRejectedResult) => errors.push(toAdminErrorMessage(r.reason, GRADUATE_EMPLOYMENT_ERROR_OPTIONS))
      if (companiesResult.status === 'rejected') fail(companiesResult)
      else if (isListOrNull(companiesResult.value)) setCompanies(companiesResult.value ?? [])
      else errors.push(companiesError)
      if (positionsResult.status === 'rejected') fail(positionsResult)
      else if (positionsResult.value && isListOrNull(positionsResult.value.positions)) setJobPositions(positionsResult.value.positions ?? [])
      else errors.push(positionsError)
      if (accessResult.status === 'rejected') fail(accessResult)
      else if (accessResult.value && isListOrNull(accessResult.value.schools)) {
        setNoAssignedSchool(accessResult.value.restricted && (accessResult.value.schools ?? []).length === 0)
      } else errors.push(accessError)
      // 複数失敗したときは理由をすべて出す（同じ文言は1回だけ）
      setLoadError([...new Set(errors)].join(' / '))
      setLoading(false)
    })
    return () => {
      cancelled = true
    }
  }, [reloadKey])

  const handleCreate = async () => {
    setError('')
    setSaving(true)
    try {
      await adminFetchJson('/api/admin/graduate-employments', {
        method: 'POST',
        headers: { ...authService.getAdminFetchHeaders(), 'Content-Type': 'application/json' },
        body: JSON.stringify({
          company_id: Number(companyId),
          job_position_id: jobPositionId ? Number(jobPositionId) : undefined,
          graduate_name: graduateName,
          graduation_year: graduationYear ? Number(graduationYear) : 0,
          school_name: schoolName,
          school_id: schoolId,
          department,
          hired_at: hiredAt,
          note,
        }),
      }, '就職情報の登録に失敗しました', GRADUATE_EMPLOYMENT_SAVE_TIMEOUT_MS)
      router.push('/admin/graduate-employments')
    } catch (e: unknown) {
      setError(toAdminErrorMessage(e, GRADUATE_EMPLOYMENT_ERROR_OPTIONS))
    } finally {
      setSaving(false)
    }
  }

  return (
    <AdminFormContainer
      title="就職情報の登録"
      maxWidth={700}
      backHref="/admin/graduate-employments"
      backLabel="一覧に戻る"
    >
      <ErrorAlert
        error={loadError}
        action={<Button color="inherit" size="small" onClick={() => setReloadKey((k) => k + 1)}>再読み込み</Button>}
      />
      <ErrorAlert error={error} />
      {noAssignedSchool && <ErrorAlert error={NO_ASSIGNED_SCHOOL_MESSAGE} />}
      {loading && (
        <Stack spacing={1} sx={{ mb: 2 }} role="status">
          <LinearProgress aria-label="選択肢を読み込み中" />
          <span>選択肢を読み込み中…</span>
        </Stack>
      )}
      {!noAssignedSchool && (
        <Stack spacing={2}>
          <TextField select label="企業" value={companyId} onChange={(e) => setCompanyId(e.target.value)} required>
            {companies.map((c) => (
              <MenuItem key={c.id} value={c.id}>{c.name}</MenuItem>
            ))}
          </TextField>
          <TextField select label="応募職種" value={jobPositionId} onChange={(e) => setJobPositionId(e.target.value)}>
            <MenuItem value="">未設定</MenuItem>
            {jobPositions.map((p) => (
              <MenuItem key={p.id} value={p.id}>{p.title} ({p.company?.name || '企業未設定'})</MenuItem>
            ))}
          </TextField>
          <TextField label="卒業生氏名" value={graduateName} onChange={(e) => setGraduateName(e.target.value)} />
          <TextField label="卒業年度" value={graduationYear} onChange={(e) => setGraduationYear(e.target.value)} type="number" />
          <TextField label="学校名" value={schoolName} onChange={(e) => setSchoolName(e.target.value)} />
          {/* 担当校が複数ある管理者のみ表示される（1校なら Backend が自動で紐付ける） */}
          <SchoolFilterSelect value={schoolId} onChange={setSchoolId} />
          <TextField label="学科/専攻" value={department} onChange={(e) => setDepartment(e.target.value)} />
          <TextField label="就職日 (YYYY-MM-DD)" value={hiredAt} onChange={(e) => setHiredAt(e.target.value)} />
          <TextField label="メモ" value={note} onChange={(e) => setNote(e.target.value)} multiline minRows={2} />
          <Button variant="contained" onClick={handleCreate} disabled={!companyId || loading || !!loadError || saving}>
            登録する
          </Button>
        </Stack>
      )}
    </AdminFormContainer>
  )
}

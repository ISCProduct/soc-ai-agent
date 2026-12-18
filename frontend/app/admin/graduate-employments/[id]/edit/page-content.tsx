'use client'

import { useEffect, useState } from 'react'
import { useParams, useRouter } from 'next/navigation'
import {
  Box,
  Button,
  CircularProgress,
  MenuItem,
  Stack,
  TextField,
} from '@mui/material'
import { authService } from '@/lib/auth'
import { useRequireAdminRole } from '@/app/admin/hooks/useRequireAdminRole'
import { adminFetchJson, toAdminErrorMessage } from '@/lib/admin/fetch'
import { GRADUATE_EMPLOYMENT_ERROR_OPTIONS, GRADUATE_EMPLOYMENT_SAVE_TIMEOUT_MS } from '../../error-options'
import { isListOrNull } from '../../list-response'
import { AdminFormContainer } from '@/components/admin/AdminFormContainer'
import { PageContainer, ADMIN_PAGE_WIDTH } from '@/components/admin/PageContainer'
import { ErrorAlert } from '@/components/common/ErrorAlert'

type Company = { id: number; name: string }
type JobPosition = { id: number; title: string; company?: Company }
type GraduateEmployment = {
  id: number
  company_id?: number
  job_position_id?: number | null
  graduate_name?: string
  graduation_year?: number
  school_name?: string
  department?: string
  hired_at?: string | null
  note?: string
}

export default function PageContent() {
  const user = useRequireAdminRole('adminOrStaff')
  return user ? <AuthorizedPageContent /> : null
}

function AuthorizedPageContent() {
  const router = useRouter()
  const { id } = useParams<{ id: string }>()

  const [companies, setCompanies] = useState<Company[]>([])
  const [jobPositions, setJobPositions] = useState<JobPosition[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const [companyId, setCompanyId] = useState('')
  const [jobPositionId, setJobPositionId] = useState('')
  const [graduateName, setGraduateName] = useState('')
  const [graduationYear, setGraduationYear] = useState('')
  const [schoolName, setSchoolName] = useState('')
  const [department, setDepartment] = useState('')
  const [hiredAt, setHiredAt] = useState('')
  const [note, setNote] = useState('')

  // 読み込みに失敗したらフォームを出さない。空のフォームのまま更新して登録内容を消さないため（SOCAIAGENT-927）
  const [loadError, setLoadError] = useState('')
  const [reloadKey, setReloadKey] = useState(0)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!id) return
    let cancelled = false
    const headers = authService.getAdminFetchHeaders()
    setLoading(true)
    setLoadError('')
    Promise.all([
      adminFetchJson<Company[] | null>('/api/admin/companies/names', { headers }, '企業名を読み込めませんでした'),
      adminFetchJson<{ positions?: JobPosition[] } | null>('/api/admin/job-positions?limit=100', { headers }, '職種を読み込めませんでした'),
      adminFetchJson<GraduateEmployment | null>(`/api/admin/graduate-employments/${id}`, { headers }, '就職情報を読み込めませんでした'),
    ])
      .then(([companiesData, positionsData, entry]) => {
        if (cancelled) return
        if (!entry?.id) {
          setLoadError('就職情報を読み込めませんでした')
          return
        }
        // 空本文の 200（undefined）や想定外の形は失敗として扱う。0件の null は正常。
        if (!isListOrNull(companiesData)) {
          setLoadError('企業名を読み込めませんでした')
          return
        }
        if (!positionsData || !isListOrNull(positionsData.positions)) {
          setLoadError('職種を読み込めませんでした')
          return
        }
        setCompanies(companiesData ?? [])
        setJobPositions(positionsData.positions ?? [])
        setCompanyId(String(entry.company_id || ''))
        setJobPositionId(String(entry.job_position_id || ''))
        setGraduateName(entry.graduate_name || '')
        setGraduationYear(String(entry.graduation_year || ''))
        setSchoolName(entry.school_name || '')
        setDepartment(entry.department || '')
        setHiredAt(entry.hired_at ? entry.hired_at.slice(0, 10) : '')
        setNote(entry.note || '')
      })
      .catch((e: unknown) => {
        if (!cancelled) setLoadError(toAdminErrorMessage(e, GRADUATE_EMPLOYMENT_ERROR_OPTIONS))
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [id, reloadKey])

  const handleUpdate = async () => {
    setError('')
    setSaving(true)
    try {
      await adminFetchJson(`/api/admin/graduate-employments/${id}`, {
        method: 'PUT',
        headers: { ...authService.getAdminFetchHeaders(), 'Content-Type': 'application/json' },
        body: JSON.stringify({
          company_id: Number(companyId),
          job_position_id: jobPositionId ? Number(jobPositionId) : undefined,
          graduate_name: graduateName,
          graduation_year: graduationYear ? Number(graduationYear) : 0,
          school_name: schoolName,
          department,
          hired_at: hiredAt,
          note,
        }),
      }, '更新に失敗しました', GRADUATE_EMPLOYMENT_SAVE_TIMEOUT_MS)
      router.push('/admin/graduate-employments')
    } catch (e: unknown) {
      setError(toAdminErrorMessage(e, GRADUATE_EMPLOYMENT_ERROR_OPTIONS))
    } finally {
      setSaving(false)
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

  if (loadError) {
    return (
      <AdminFormContainer
        title="就職情報の編集"
        maxWidth={ADMIN_PAGE_WIDTH.form}
        backHref="/admin/graduate-employments"
        backLabel="一覧に戻る"
      >
        <ErrorAlert
          error={loadError}
          action={<Button color="inherit" size="small" onClick={() => setReloadKey((k) => k + 1)}>再読み込み</Button>}
        />
      </AdminFormContainer>
    )
  }

  return (
    <AdminFormContainer
      title="就職情報の編集"
      maxWidth={ADMIN_PAGE_WIDTH.form}
      backHref="/admin/graduate-employments"
      backLabel="一覧に戻る"
    >
      <ErrorAlert error={error} />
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
        <TextField label="学科/専攻" value={department} onChange={(e) => setDepartment(e.target.value)} />
        <TextField label="就職日 (YYYY-MM-DD)" value={hiredAt} onChange={(e) => setHiredAt(e.target.value)} />
        <TextField label="メモ" value={note} onChange={(e) => setNote(e.target.value)} multiline minRows={2} />
        <Button variant="contained" onClick={handleUpdate} disabled={!companyId || saving}>
          更新する
        </Button>
      </Stack>
    </AdminFormContainer>
  )
}

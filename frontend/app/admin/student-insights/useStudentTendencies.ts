'use client'

import { useCallback, useEffect, useState } from 'react'
import { authService } from '@/lib/auth'
import { adminFetchJson, adminPermissionErrorOptions, toAdminErrorMessage } from '@/lib/admin/fetch'
import type { SchoolAccessResolution } from '@/lib/admin/school-access'
import { displayIndustries, INACTIVE_DAYS, type StudentTendency } from '@/lib/admin/student-insights'
import { LOW_MATCH_THRESHOLD } from '@/lib/low-match'
import { sendTeacherGuidance } from '@/lib/teacher-guidance'

const TENDENCIES_ERROR = '傾向分析データの取得に失敗しました'
const TENDENCIES_ERROR_OPTIONS = adminPermissionErrorOptions(
  TENDENCIES_ERROR, '生徒の傾向分析を閲覧する権限がありません。',
)

export type GuidanceKind = 'low_match' | 'resume'
export const guidanceKey = (userId: number, kind: GuidanceKind) => `${userId}:${kind}`

/**
 * 生徒の傾向分析の一覧の取得・絞り込み・案内の送信（SOCAIAGENT-552 で page-content から分けた）。
 * 処理の中身は分ける前と同じ。
 */
export function useStudentTendencies(email: string) {
  const [adminEmail, setAdminEmail] = useState('')
  const [students, setStudents] = useState<StudentTendency[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(0)
  const [rowsPerPage, setRowsPerPage] = useState(25)
  const [query, setQuery] = useState('')
  const [lowMatchOnly, setLowMatchOnly] = useState(false)
  const [resumeNeedsAttentionOnly, setResumeNeedsAttentionOnly] = useState(false)
  const [inactiveOnly, setInactiveOnly] = useState(false)
  // 初回取得前は Empty ではなく Skeleton を出す
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [error, setError] = useState('')
  // 送信中・送信済は「生徒×案内種別」単位で持つ（同時送信や2種類目の案内を妨げない）
  const [sendingKeys, setSendingKeys] = useState<Set<string>>(() => new Set())
  const [sentKeys, setSentKeys] = useState<Set<string>>(() => new Set())
  const [schoolId, setSchoolId] = useState<number | undefined>(undefined)
  // 担当校を持つ管理者は school_id が必須(無いと403)なので、学校が確定するまで取得しない
  const [schoolRequired, setSchoolRequired] = useState<boolean | null>(null)

  useEffect(() => {
    // 教員入口の「対応が必要な学生」から ?inactive_days=14 で来たら絞り込んだ状態で開く（#1573）。
    // 取得は adminEmail が入るまで走らないので、同じ描画で両方を確定させる。
    const params = new URLSearchParams(window.location.search)
    setInactiveOnly(params.has('inactive_days'))
    setLowMatchOnly(params.get('low_match_only') === 'true')
    setResumeNeedsAttentionOnly(params.get('resume_needs_attention_only') === 'true')
    // 入口で選んだ学校（SOCAIAGENT-1054）。担当外の値は SchoolFilterSelect が解決時に1校目へ戻す。
    const urlSchoolId = Number(params.get('school_id'))
    if (Number.isInteger(urlSchoolId) && urlSchoolId > 0) setSchoolId(urlSchoolId)
    setAdminEmail(email)
  }, [email])

  const onSchoolResolved = (result: SchoolAccessResolution) => {
    if (result.ok && (!result.access.restricted || result.access.schools.length > 0)) {
      setLoadError('')
      setSchoolRequired(result.access.restricted)
      return
    }
    setSchoolRequired(null)
    setStudents([])
    setTotal(0)
    setLoadError(result.ok ? '担当校が設定されていません。担当の管理者に確認してください。' : result.error)
    setLoading(false)
  }

  const fetchStudents = useCallback(async (isCancelled?: () => boolean) => {
    if (!adminEmail || schoolRequired === null) return
    if (schoolRequired && schoolId === undefined) return
    setLoading(true)
    setLoadError('')
    setError('')
    try {
      const params = new URLSearchParams({
        limit: String(rowsPerPage),
        offset: String(page * rowsPerPage),
        ...(query ? { q: query } : {}),
        ...(schoolId !== undefined ? { school_id: String(schoolId) } : {}),
        ...(lowMatchOnly ? { low_match_only: 'true' } : {}),
        ...(resumeNeedsAttentionOnly ? { resume_needs_attention_only: 'true' } : {}),
        ...(inactiveOnly ? { inactive_days: String(INACTIVE_DAYS) } : {}),
      })
      const data = await adminFetchJson<{ students?: StudentTendency[]; total?: number }>(`/api/admin/teacher/students/tendency-analysis?${params}`, {
        headers: authService.getAdminFetchHeaders(),
      }, TENDENCIES_ERROR)
      if (isCancelled?.()) return
      setStudents(data.students ?? [])
      setTotal(data.total ?? 0)
    } catch (e: unknown) {
      if (isCancelled?.()) return
      setStudents([])
      setTotal(0)
      setLoadError(toAdminErrorMessage(e, TENDENCIES_ERROR_OPTIONS))
    } finally {
      if (!isCancelled?.()) setLoading(false)
    }
  }, [adminEmail, schoolRequired, schoolId, page, rowsPerPage, query, lowMatchOnly, resumeNeedsAttentionOnly, inactiveOnly])

  const filtered = Boolean(query) || lowMatchOnly || resumeNeedsAttentionOnly || inactiveOnly
  const conditions = [
    ...(query ? [`検索: ${query}`] : []),
    ...(inactiveOnly ? [`最近${INACTIVE_DAYS}日間、活動がない`] : []),
    ...(lowMatchOnly ? [`マッチ度${LOW_MATCH_THRESHOLD}未満の応募がある`] : []),
    ...(resumeNeedsAttentionOnly ? ['履歴書要対応'] : []),
  ]

  // 絞り込み前の全体件数。既存APIを条件なし・limit=1で呼んで total だけ使う（担当校は維持）
  const [baselineTotal, setBaselineTotal] = useState<number | null>(null)
  useEffect(() => {
    if (!filtered || !adminEmail || schoolRequired === null) return
    if (schoolRequired && schoolId === undefined) return
    let cancelled = false
    const params = new URLSearchParams({ limit: '1', offset: '0', ...(schoolId !== undefined ? { school_id: String(schoolId) } : {}) })
    setBaselineTotal(null)
    adminFetchJson<{ total?: number }>(`/api/admin/teacher/students/tendency-analysis?${params}`, {
      headers: authService.getAdminFetchHeaders(),
    }, TENDENCIES_ERROR)
      .then((d) => { if (!cancelled) setBaselineTotal(d.total ?? 0) })
      .catch(() => { /* 全体件数が取れなくても一覧は使える。件数だけ出さない */ })
    return () => { cancelled = true }
  }, [filtered, adminEmail, schoolRequired, schoolId])
  const overallTotal = filtered ? baselineTotal : total

  const clearFilters = () => {
    // 教員入口のリンクで付いた絞り込みの URL パラメータも消す（担当校など他のパラメータは残す）
    const url = new URL(window.location.href)
    for (const k of ['inactive_days', 'low_match_only', 'resume_needs_attention_only']) url.searchParams.delete(k)
    window.history.replaceState(window.history.state, '', url)
    setQuery('')
    setLowMatchOnly(false)
    setResumeNeedsAttentionOnly(false)
    setInactiveOnly(false)
    setPage(0)
  }

  // 検索入力のたびに投げると古いレスポンスが新しい結果を上書きするため、デバウンス+キャンセルする
  useEffect(() => {
    let cancelled = false
    const timer = setTimeout(() => {
      fetchStudents(() => cancelled)
    }, query ? 400 : 0)
    return () => { cancelled = true; clearTimeout(timer) }
  }, [fetchStudents, query])

  const sendGuidance = async (s: StudentTendency, kind: GuidanceKind) => {
    const key = guidanceKey(s.user_id, kind)
    setSendingKeys((prev) => new Set(prev).add(key))
    setError('')
    try {
      await sendTeacherGuidance(s.user_id, {
        kind,
        suggested_industries: displayIndustries(s).map((i) => i.industry_name),
      })
      setSentKeys((prev) => new Set(prev).add(key))
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : '案内の送信に失敗しました')
    } finally {
      setSendingKeys((prev) => {
        const next = new Set(prev)
        next.delete(key)
        return next
      })
    }
  }

  return {
    students,
    total,
    page,
    setPage,
    rowsPerPage,
    setRowsPerPage,
    query,
    setQuery,
    lowMatchOnly,
    setLowMatchOnly,
    resumeNeedsAttentionOnly,
    setResumeNeedsAttentionOnly,
    inactiveOnly,
    setInactiveOnly,
    loading,
    loadError,
    error,
    setError,
    sendingKeys,
    sentKeys,
    schoolId,
    setSchoolId,
    onSchoolResolved,
    filtered,
    conditions,
    overallTotal,
    clearFilters,
    sendGuidance,
  }
}

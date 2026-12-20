'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { authService, type User } from '@/lib/auth'
import { joinCertifications, splitCertifications } from '@/lib/profile'

export type SchoolsStatus = 'idle' | 'loading' | 'ready' | 'error'

/**
 * 学校名の選択肢（「その他」以外）を、利用者の学園の学校の一覧から取る（SOCAIAGENT-988）。
 * 一覧に無い学校名は「その他」と自由入力で持つ。
 */
async function fetchSchoolNames(signal: AbortSignal): Promise<string[]> {
  const res = await fetch('/api/bff/user/schools', { headers: authService.getUserFetchHeaders(), signal })
  if (!res.ok) throw new Error('failed')
  const data: unknown = await res.json()
  const rows = (data as { schools?: unknown } | null)?.schools
  if (!Array.isArray(rows)) throw new Error('invalid')
  return rows.flatMap((r: unknown) => {
    const name = (r as { name?: unknown } | null)?.name
    return typeof name === 'string' && name ? [name] : []
  })
}

export type TargetLevel = '新卒' | '中途'

const isTargetLevel = (v: unknown): v is TargetLevel => v === '新卒' || v === '中途'

/**
 * プロフィールの編集フォームの値と保存（SOCAIAGENT-539 で page-content から分けた）。
 * 保存できたら、保存し直した利用者を onSaved に渡す。初回の登録なら、ホームへ進むのは呼び出し側。
 */
export function useProfileForm() {
  const [name, setName] = useState('')
  const [targetLevel, setTargetLevel] = useState('新卒')
  const [schoolName, setSchoolName] = useState('')
  const [schoolOption, setSchoolOption] = useState('other')
  const [certificationsAcquired, setCertificationsAcquired] = useState<string[]>([])
  const [certificationsInProgress, setCertificationsInProgress] = useState('')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [saved, setSaved] = useState(false)
  const [isFirstTime, setIsFirstTime] = useState(false)
  const [schoolOptions, setSchoolOptions] = useState<string[]>([])
  const [schoolsStatus, setSchoolsStatus] = useState<SchoolsStatus>('idle')
  // 一覧が後から届いたとき、読み込んだ学校名が一覧にあれば選択肢に切り替えるのに使う
  const schoolNameRef = useRef('')
  const schoolOptionsRef = useRef<string[]>([])
  const schoolsAbort = useRef<AbortController | null>(null)

  useEffect(() => () => schoolsAbort.current?.abort(), [])

  /** 学校の一覧を1回だけ取りに行く（ログインしている利用者の画面を出すときに呼ぶ） */
  const loadSchools = useCallback(() => {
    if (schoolsAbort.current) return
    const controller = new AbortController()
    schoolsAbort.current = controller
    setSchoolsStatus('loading')
    fetchSchoolNames(controller.signal)
      .then((names) => {
        if (controller.signal.aborted) return
        schoolOptionsRef.current = names
        setSchoolOptions(names)
        setSchoolsStatus('ready')
        const loaded = schoolNameRef.current
        setSchoolOption((prev) => (prev === 'other' && names.includes(loaded) ? loaded : prev))
      })
      .catch(() => {
        if (!controller.signal.aborted) setSchoolsStatus('error')
      })
  }, [])

  /** 保存されている利用者の情報で、フォームを埋める */
  const loadFrom = useCallback((storedUser: User) => {
    setName(storedUser.name || '')

    const storedSchool = storedUser.school_name || ''
    schoolNameRef.current = storedSchool
    setSchoolOption(schoolOptionsRef.current.includes(storedSchool) ? storedSchool : 'other')
    setSchoolName(storedSchool)
    loadSchools()

    setCertificationsAcquired(splitCertifications(storedUser.certifications_acquired))
    setCertificationsInProgress(storedUser.certifications_in_progress || '')

    if (isTargetLevel(storedUser.target_level)) {
      setTargetLevel(storedUser.target_level)
    }

    // 初回セットアップかどうか（target_levelが未設定なら初回）
    setIsFirstTime(!isTargetLevel(storedUser.target_level))
  }, [loadSchools])

  /** 表示用の学校名（選択肢から選んだときはその名前、「その他」なら入力した名前） */
  const displaySchoolName = schoolOption === 'other' ? schoolName : schoolOption

  const submit = async (user: User, onSaved: (updated: User | null) => void) => {
    // required は空文字しか止めない。空白だけの名前・学校名は保存させない
    const trimmedName = name.trim()
    const finalSchoolName = displaySchoolName.trim()
    if (!trimmedName) {
      setError('名前を入力してください')
      return
    }
    if (!finalSchoolName) {
      setError('学校名を入力してください')
      return
    }

    setError('')
    setSaving(true)
    try {
      const response = await authService.updateProfile(
        user.user_id,
        trimmedName,
        targetLevel,
        finalSchoolName,
        joinCertifications(certificationsAcquired),
        certificationsInProgress,
      )
      await authService.saveAuth(response)
      setSaved(true)
      onSaved(authService.getStoredUser())
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : '保存に失敗しました')
    } finally {
      setSaving(false)
    }
  }

  return {
    values: { name, targetLevel, schoolName, schoolOption, certificationsAcquired, certificationsInProgress },
    setName,
    setTargetLevel,
    setSchoolName,
    setSchoolOption,
    setCertificationsAcquired,
    setCertificationsInProgress,
    displaySchoolName,
    schoolOptions,
    schoolsStatus,
    error,
    dismissError: () => setError(''),
    saving,
    saved,
    closeSaved: () => setSaved(false),
    isFirstTime,
    loadFrom,
    submit,
  }
}

export type ProfileForm = ReturnType<typeof useProfileForm>

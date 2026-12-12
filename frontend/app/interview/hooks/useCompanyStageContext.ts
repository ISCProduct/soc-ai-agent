'use client'

import { useEffect, useState } from 'react'
import { authService } from '@/lib/auth'
import { fetchWithTimeout } from '@/lib/fetch-timeout'
import {
  parseCompanyJobPositions,
  stageFromSchedule,
  type CompanyJobPosition,
  type InterviewStage,
} from '../interviewStage'

/**
 * 選んだ企業の募集職種と、予定にあるその企業の次の面接の段階を取る（SOCAIAGENT-853）。
 * どちらも付加情報なので、取得中・失敗は「無し」として扱い、選択を止めない。
 * 企業を切り替えたら前の企業の結果は消し、遅れて返った前の応答は捨てる。
 */
export function useCompanyStageContext(companyId: number, companyName: string) {
  const [positions, setPositions] = useState<CompanyJobPosition[]>([])
  const [scheduledStage, setScheduledStage] = useState<InterviewStage | ''>('')

  useEffect(() => {
    setPositions([])
    if (companyId <= 0) return
    let cancelled = false
    void fetchWithTimeout(`/api/companies/${companyId}/job-positions`, { cache: 'no-store' })
      .then(async (res) => {
        if (!res.ok) return
        const raw: unknown = await res.json()
        if (!cancelled) setPositions(parseCompanyJobPositions(raw))
      })
      .catch(() => { /* 募集職種は無くても従来の候補で選べる */ })
    return () => { cancelled = true }
  }, [companyId])

  useEffect(() => {
    setScheduledStage('')
    const name = companyName.trim()
    if (!name) return
    let cancelled = false
    void fetchWithTimeout('/api/schedule', { headers: authService.getUserFetchHeaders(), cache: 'no-store' })
      .then(async (res) => {
        if (!res.ok) return
        const raw: unknown = await res.json()
        if (!cancelled) setScheduledStage(stageFromSchedule(raw, name))
      })
      .catch(() => { /* 予定が読めなければ学生が選ぶ */ })
    return () => { cancelled = true }
  }, [companyName])

  return { positions, scheduledStage }
}

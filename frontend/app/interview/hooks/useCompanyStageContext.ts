'use client'

import { useEffect, useMemo, useState } from 'react'
import { authService } from '@/lib/auth'
import { fetchWithTimeout } from '@/lib/fetch-timeout'
import {
  parseCompanyJobPositions,
  stageFromSchedule,
  type CompanyJobPosition,
  type InterviewStage,
} from '../interviewStage'

/** 予定から決めた段階と、それがどの企業名に対するものか。予定を取り終えるまでは null */
export type ScheduledStage = { companyName: string; stage: InterviewStage | '' }

/**
 * 選んだ企業の募集職種と、予定にあるその企業の次の面接の段階を取る（SOCAIAGENT-853）。
 * どちらも付加情報なので、取得中・失敗は「無し」として扱い、選択を止めない。
 * 企業を切り替えたら前の企業の募集職種は消し、遅れて返った前の応答は捨てる。
 * 予定の一覧は最初に1回だけ取り、企業名が変わったら手元の一覧から段階を出し直す（入力1文字ごとに取らない）。
 */
export function useCompanyStageContext(companyId: number, companyName: string) {
  const [positions, setPositions] = useState<CompanyJobPosition[]>([])
  const [events, setEvents] = useState<unknown[] | null>(null)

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
    let cancelled = false
    void fetchWithTimeout('/api/schedule', { headers: authService.getUserFetchHeaders(), cache: 'no-store' })
      .then(async (res) => {
        const raw: unknown = res.ok ? await res.json() : []
        if (!cancelled) setEvents(Array.isArray(raw) ? raw : [])
      })
      // 予定が読めなければ学生が選ぶ（取り終えた扱いにして、指定なしを返す）
      .catch(() => { if (!cancelled) setEvents([]) })
    return () => { cancelled = true }
  }, [])

  const name = companyName.trim()
  const scheduled = useMemo<ScheduledStage | null>(
    () => (events === null ? null : { companyName: name, stage: stageFromSchedule(events, name) }),
    [events, name],
  )

  return { positions, scheduled }
}

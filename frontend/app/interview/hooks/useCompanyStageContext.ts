'use client'

import { useCallback, useEffect, useMemo, useState } from 'react'
import { authService } from '@/lib/auth'
import { fetchAndReadWithTimeout, LIST_FETCH_TIMEOUT_MS } from '@/lib/fetch-timeout'
import {
  parseCompanyJobPositions,
  stageFromSchedule,
  type CompanyJobPosition,
  type InterviewStage,
} from '../interviewStage'

/** 失敗の応答はエラーにし、成功なら本文を JSON で読む（タイムアウトの内側で呼ぶ） */
async function readJson(res: Response): Promise<unknown> {
  if (!res.ok) throw new Error(`${res.url} ${res.status}`)
  return res.json()
}

/** 予定から決めた段階と、それがどの企業名に対するものか。予定を取り終えるまでは null */
export type ScheduledStage = { companyName: string; stage: InterviewStage | '' }

/**
 * 選んだ企業の募集職種と、予定にあるその企業の次の面接の段階を取る（SOCAIAGENT-853）。
 * どちらも付加情報なので、取得中・失敗でも手で選べる。失敗は正常な0件と区別して取得ごとに返し、再試行できる。
 * 予定が読めないあいだは scheduled を null のままにする（取り直せたら、その時点で段階を選べるように）。
 * 企業を切り替えたら前の企業の募集職種は消し、遅れて返った前の応答は捨てる。
 * 本文の読み取りまでタイムアウトを効かせる（本文が止まってもエラーにして再試行できるように）。
 * 予定の一覧は最初に1回（と再試行のとき）だけ取り、企業名が変わったら手元の一覧から段階を出し直す（入力1文字ごとに取らない）。
 */
export function useCompanyStageContext(companyId: number, companyName: string) {
  const [positions, setPositions] = useState<CompanyJobPosition[]>([])
  const [positionsError, setPositionsError] = useState(false)
  const [positionsKey, setPositionsKey] = useState(0)
  const [events, setEvents] = useState<unknown[] | null>(null)
  const [scheduleError, setScheduleError] = useState(false)
  const [scheduleKey, setScheduleKey] = useState(0)

  useEffect(() => {
    setPositions([])
    setPositionsError(false)
    if (companyId <= 0) return
    let cancelled = false
    void fetchAndReadWithTimeout(`/api/companies/${companyId}/job-positions`, { cache: 'no-store' }, LIST_FETCH_TIMEOUT_MS, readJson)
      .then((raw) => { if (!cancelled) setPositions(parseCompanyJobPositions(raw)) })
      .catch(() => { if (!cancelled) setPositionsError(true) })
    return () => { cancelled = true }
  }, [companyId, positionsKey])

  useEffect(() => {
    let cancelled = false
    setScheduleError(false)
    void fetchAndReadWithTimeout('/api/schedule', { headers: authService.getUserFetchHeaders(), cache: 'no-store' }, LIST_FETCH_TIMEOUT_MS, readJson)
      .then((raw) => { if (!cancelled) setEvents(Array.isArray(raw) ? raw : []) })
      .catch(() => { if (!cancelled) setScheduleError(true) })
    return () => { cancelled = true }
  }, [scheduleKey])

  const retryPositions = useCallback(() => setPositionsKey((k) => k + 1), [])
  const retrySchedule = useCallback(() => setScheduleKey((k) => k + 1), [])

  const name = companyName.trim()
  const scheduled = useMemo<ScheduledStage | null>(
    () => (events === null ? null : { companyName: name, stage: stageFromSchedule(events, name) }),
    [events, name],
  )

  return { positions, positionsError, retryPositions, scheduled, scheduleError, retrySchedule }
}

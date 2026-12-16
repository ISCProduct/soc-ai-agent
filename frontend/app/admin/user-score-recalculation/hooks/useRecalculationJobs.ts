import { useCallback, useEffect, useRef, useState } from 'react'
import { authService } from '@/lib/auth'
import type { Job, JobStatus, Preview } from '../types'

function isJobStatus(value: unknown): value is JobStatus {
  return value === 'running' || value === 'paused' || value === 'completed' || value === 'cancelled'
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

function parsePreview(value: unknown): Preview | null {
  if (!isRecord(value)) return null
  const { calculation_version, eligible_sessions, unsupported_sessions, estimated_llm_calls, estimated_cost_usd, cost_estimate_note } = value
  if (
    typeof calculation_version !== 'string' ||
    typeof eligible_sessions !== 'number' ||
    typeof unsupported_sessions !== 'number' ||
    typeof estimated_llm_calls !== 'number' ||
    typeof estimated_cost_usd !== 'number' ||
    typeof cost_estimate_note !== 'string'
  ) return null
  const active_job = parseJob(value.active_job)
  if (value.active_job !== null && !active_job) return null
  return { calculation_version, eligible_sessions, unsupported_sessions, estimated_llm_calls, estimated_cost_usd, cost_estimate_note, active_job }
}

function parseJob(value: unknown): Job | null {
  if (!isRecord(value)) return null
  const { id, calculation_version, status, total_sessions, processed_sessions, failed_sessions, estimated_cost_usd, last_error } = value
  if (
    typeof id !== 'number' ||
    typeof calculation_version !== 'string' ||
    !isJobStatus(status) ||
    typeof total_sessions !== 'number' ||
    typeof processed_sessions !== 'number' ||
    typeof failed_sessions !== 'number' ||
    typeof estimated_cost_usd !== 'number'
  ) return null
  return {
    id,
    calculation_version,
    status,
    total_sessions,
    processed_sessions,
    failed_sessions,
    estimated_cost_usd,
    last_error: typeof last_error === 'string' ? last_error : undefined,
  }
}

function errorMessage(value: unknown, fallback: string): string {
  if (isRecord(value) && typeof value.message === 'string') return value.message
  if (isRecord(value) && typeof value.error === 'string') return value.error
  return fallback
}

export function useRecalculationJobs() {
  const [preview, setPreview] = useState<Preview | null>(null)
  const [job, setJob] = useState<Job | null>(null)
  const [loading, setLoading] = useState(true)
  const [processing, setProcessing] = useState(false)
  const [rollbackMessage, setRollbackMessage] = useState('')
  const [dryRunText, setDryRunText] = useState('')
  const [dryRunning, setDryRunning] = useState(false)
  const [error, setError] = useState('')
  const stopRequested = useRef(false)
  const activeJobID = useRef<number | null>(null)

  const request = useCallback(async (path: string, method: 'GET' | 'POST' = 'GET'): Promise<unknown> => {
    const response = await fetch(`/api/admin/user-score-recalculation/${path}`, {
      method,
      headers: authService.getAdminFetchHeaders(),
    })
    const body: unknown = await response.json()
    if (!response.ok) throw new Error(errorMessage(body, `HTTP ${response.status}`))
    return body
  }, [])

  const runBatches = useCallback(async (jobID: number) => {
    if (activeJobID.current === jobID) return
    activeJobID.current = jobID
    stopRequested.current = false
    setProcessing(true)
    setError('')
    try {
      while (!stopRequested.current) {
        const nextJob = parseJob(await request(`jobs/${jobID}/run`, 'POST'))
        // 応答待ちの間に一時停止された場合、この応答は pause より前の状態なので反映しない。
        if (stopRequested.current) break
        if (!nextJob) throw new Error('再計算の進捗を読み取れませんでした')
        setJob(nextJob)
        if (nextJob.status !== 'running') break
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : '再計算に失敗しました')
    } finally {
      activeJobID.current = null
      setProcessing(false)
    }
  }, [request])

  const loadData = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const newPreview = parsePreview(await request('preview'))
      if (!newPreview) throw new Error('再計算対象の見積もりを読み取れませんでした')
      setPreview(newPreview)
      const storedID = window.localStorage.getItem('user-score-recalculation-job')
      if (newPreview.active_job) {
        // 自分が始めたジョブだけ自動で続ける。他の管理者のジョブは、開いただけで
        // 費用が発生しないように「続行」を押すまで動かさない。
        setJob(newPreview.active_job)
        if (newPreview.active_job.status === 'running' && storedID === String(newPreview.active_job.id)) {
          void runBatches(newPreview.active_job.id)
        }
      } else if (storedID) {
        // 進行中のジョブが無ければ、前回のジョブの結果を表示する。
        const storedJob = parseJob(await request(`jobs/${encodeURIComponent(storedID)}`))
        if (storedJob) setJob(storedJob)
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : '再計算対象を取得できませんでした')
    } finally {
      setLoading(false)
    }
  }, [request, runBatches])

  useEffect(() => {
    void loadData()
    return () => { stopRequested.current = true }
  }, [loadData])

  const startJob = async () => {
    setError('')
    try {
      const newJob = parseJob(await request('jobs', 'POST'))
      if (!newJob) throw new Error('再計算ジョブを読み取れませんでした')
      setJob(newJob)
      window.localStorage.setItem('user-score-recalculation-job', String(newJob.id))
      if (newJob.status === 'running') void runBatches(newJob.id)
    } catch (e) {
      setError(e instanceof Error ? e.message : '再計算ジョブを開始できませんでした')
    }
  }

  const pauseJob = async () => {
    if (!job) return
    stopRequested.current = true
    let pauseError = ''
    try {
      await request(`jobs/${job.id}/pause`, 'POST')
    } catch (e) {
      pauseError = e instanceof Error ? e.message : '再計算を一時停止できませんでした'
    }
    // run の応答は捨てているので、pause の成否にかかわらず停止後の状態をサーバーから取り直す。
    // 最終バッチの完了と競合すると pause は失敗するが、ジョブは completed になっている。
    try {
      const updated = parseJob(await request(`jobs/${job.id}`))
      if (!updated) throw new Error('一時停止状態を読み取れませんでした')
      setJob(updated)
      if (pauseError && updated.status === 'running') setError(pauseError)
    } catch (e) {
      setError(pauseError || (e instanceof Error ? e.message : '再計算の状態を取得できませんでした'))
    }
  }

  const resumeJob = async () => {
    if (!job) return
    try {
      const updated = parseJob(await request(`jobs/${job.id}/resume`, 'POST'))
      if (!updated) throw new Error('再開状態を読み取れませんでした')
      setJob(updated)
      void runBatches(updated.id)
    } catch (e) {
      setError(e instanceof Error ? e.message : '再計算を再開できませんでした')
    }
  }

  const continueJob = () => {
    if (!job) return
    window.localStorage.setItem('user-score-recalculation-job', String(job.id))
    void runBatches(job.id)
  }

  const cancelJob = async () => {
    if (!job) return
    setError('')
    try {
      const updated = parseJob(await request(`jobs/${job.id}/cancel`, 'POST'))
      if (!updated) throw new Error('中止状態を読み取れませんでした')
      setJob(updated)
    } catch (e) {
      setError(e instanceof Error ? e.message : '再計算を中止できませんでした')
    }
  }

  const runDryRun = async () => {
    setError('')
    setDryRunning(true)
    try {
      const body = await request('dry-run', 'POST')
      if (!isRecord(body) || typeof body.text !== 'string') throw new Error('ドライランの結果を読み取れませんでした')
      setDryRunText(body.text)
    } catch (e) {
      setError(e instanceof Error ? e.message : 'ドライランに失敗しました')
    } finally {
      setDryRunning(false)
    }
  }

  const rollbackJob = async () => {
    if (!job) return
    setError('')
    setRollbackMessage('')
    setProcessing(true)
    let restored = 0
    let skipped = 0
    let matchingFailed = 0
    // 戻さなかったセッションの控えは残るので、前回の続きの位置（next_after_id）から進める
    let afterID = 0
    try {
      for (;;) {
        const body = await request(`jobs/${job.id}/rollback${afterID > 0 ? `?after_id=${afterID}` : ''}`, 'POST')
        if (
          !isRecord(body) ||
          typeof body.restored !== 'number' ||
          typeof body.skipped !== 'number' ||
          typeof body.matching_failed !== 'number' ||
          typeof body.remaining !== 'number' ||
          typeof body.next_after_id !== 'number'
        ) throw new Error('復元の結果を読み取れませんでした')
        restored += body.restored
        skipped += body.skipped
        matchingFailed += body.matching_failed
        if (body.remaining === 0) break
        // カーソルが進まなければ止める（同じ範囲を繰り返さない）
        if (body.next_after_id <= afterID) throw new Error('元に戻す処理が進みませんでした。時間をおいてやり直してください')
        afterID = body.next_after_id
      }
      setRollbackMessage(
        `${restored} セッションを元に戻しました。再計算の後に更新があった ${skipped} セッションは、その更新を消さないよう戻していません（控えは残しています）。` +
        (matchingFailed > 0 ? `${matchingFailed} セッションは企業マッチングを更新できませんでした。` : ''),
      )
      void loadData()
    } catch (e) {
      setError(e instanceof Error ? e.message : '元に戻せませんでした')
    } finally {
      setProcessing(false)
    }
  }

  return {
    preview, job, loading, processing, rollbackMessage, dryRunText, dryRunning, error,
    loadData, startJob, pauseJob, resumeJob, continueJob, cancelJob, runDryRun, rollbackJob,
  }
}

/**
 * 面接履歴のレポート欄の状態。サーバーは失敗を返さないため、終了時刻からの経過で判定する（SOCAIAGENT-1062）。
 */
import { parseReportProgress } from './reportProgress'

export const HISTORY_REPORT_STALE_MS = 10 * 60 * 1000
export const HISTORY_REPORT_POLL_MS = 10 * 1000
// ヘッダー待ちは15秒で切れるが、本文の読み込みは止まっても戻らない
export const HISTORY_REPORT_POLL_HANG_MS = 30 * 1000
export const HISTORY_REPORT_RETRY_FAILED_MESSAGE = '時間をおいて再試行してください'

const retryStorageKey = (sessionId: number) => `history-report-retry:${sessionId}`

export function readHistoryReportRetry(sessionId: number): number | null {
  try {
    const raw = sessionStorage.getItem(retryStorageKey(sessionId))
    if (!raw) return null
    const started = Number(raw)
    return Number.isFinite(started) ? started : null
  } catch {
    return null
  }
}

export function writeHistoryReportRetry(sessionId: number, startedAtMs: number) {
  try {
    sessionStorage.setItem(retryStorageKey(sessionId), String(startedAtMs))
  } catch {
    // 保存できなくても、同じ画面のあいだはメモリ上の起点で判定する
  }
}

export function clearHistoryReportRetry(sessionId: number) {
  try {
    sessionStorage.removeItem(retryStorageKey(sessionId))
  } catch {
    // 消せなくても、レポート到着後は ready になる
  }
}

export type HistoryReportState = 'not_finished' | 'ready' | 'generating' | 'failed'

type HistoryReportSession = {
  status: string
  ended_at?: string
  report_stage?: string
  report_percent?: number
  report_failed_reason?: string | null
}

export function historyReportState(
  session: HistoryReportSession,
  hasReport: boolean,
  nowMs: number,
  retryStartedAtMs?: number | null,
): HistoryReportState {
  if (session.status !== 'finished') return 'not_finished'
  if (hasReport) return 'ready'
  // 再投入後の失敗は、サーバーが失敗を返さないため起点から10分で判定する
  if (retryStartedAtMs != null) {
    return nowMs - retryStartedAtMs >= HISTORY_REPORT_STALE_MS ? 'failed' : 'generating'
  }
  if (parseReportProgress(session)?.stage === 'failed') return 'failed'
  if (!session.ended_at) return 'failed'
  const endedMs = Date.parse(session.ended_at)
  if (Number.isNaN(endedMs)) return 'failed'
  return nowMs - endedMs >= HISTORY_REPORT_STALE_MS ? 'failed' : 'generating'
}

/**
 * 面接履歴のレポート欄の状態。サーバーは失敗を返さないため、終了時刻からの経過で判定する（SOCAIAGENT-1062）。
 */
import { parseReportProgress } from './reportProgress'

export const HISTORY_REPORT_STALE_MS = 10 * 60 * 1000
export const HISTORY_REPORT_POLL_MS = 10 * 1000
export const HISTORY_REPORT_RETRY_FAILED_MESSAGE = '時間をおいて再試行してください'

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

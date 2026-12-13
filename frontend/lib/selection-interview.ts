import { formatDateTime } from '@/lib/i18n/format'
import { isTerminalStatus, normalizeApplicationStatus } from '@/lib/application-status'

// 本選考の選考ステップと面接の予定（SOCAIAGENT-911）。企業ポータルと学生画面で共有する。
// 値と遷移ルールは Backend の services/application/selection_stage.go と揃えること。

export type SelectionStage = 'screening' | 'first' | 'second' | 'final' | 'offer' | 'rejected'
export type InterviewStage = 'first' | 'second' | 'final'
export type MeetingProvider = 'zoom' | 'meet'

export interface SelectionInterview {
  id: number
  application_id: number
  stage: InterviewStage
  scheduled_at: string
  meeting_provider: MeetingProvider
  meeting_url: string
  created_at: string
}

/** 選考ボードの列の並び。進む順で、不合格は最後に置く。 */
export const SELECTION_STAGES: SelectionStage[] = ['screening', 'first', 'second', 'final', 'offer', 'rejected']

export const SELECTION_STAGE_LABELS: Record<SelectionStage, string> = {
  screening: '書類',
  first: '一次面接',
  second: '二次面接',
  final: '最終面接',
  offer: '内定',
  rejected: '不合格',
}

export const INTERVIEW_STAGES: InterviewStage[] = ['first', 'second', 'final']

export const MEETING_PROVIDER_LABELS: Record<MeetingProvider, string> = {
  zoom: 'Zoom',
  meet: 'Google Meet',
}

// 会議に入るパスだけを許す（正規ホスト上の転送ページを経由させない）。Backend の meetingPathPatterns と揃える。
const MEETING_PATH_PATTERNS: Record<MeetingProvider, RegExp> = {
  zoom: /^\/(j|w|my)\/[A-Za-z0-9._-]+$/,
  meet: /^\/[a-z]{3}-[a-z]{4}-[a-z]{3}$/,
}

/**
 * 選考ステータスが進行中か（終了状態・未応募は false）。
 * 選考ステップは進行中の応募でしか動かせない（Backend の isOpenApplication と同じ）。
 */
export function isOpenApplicationStatus(status: string): boolean {
  return normalizeApplicationStatus(status) !== 'not_applied' && !isTerminalStatus(status)
}

const PROGRESS: SelectionStage[] = ['screening', 'first', 'second', 'final', 'offer']

/** 既知の段階へ寄せる。未設定・未知の値は書類として扱う（Backend と同じ）。 */
export function toSelectionStage(value: string | undefined): SelectionStage {
  return SELECTION_STAGES.find((s) => s === value) ?? 'screening'
}

/** 次に進める段階。内定・不合格の後は無い。段飛ばし・逆行はしない。 */
export function nextSelectionStage(stage: SelectionStage): SelectionStage | null {
  const i = PROGRESS.indexOf(stage)
  if (i < 0 || i >= PROGRESS.length - 1) return null
  return PROGRESS[i + 1]
}

/** 不合格にできるか。内定と不合格の後はできない。 */
export function canRejectStage(stage: SelectionStage): boolean {
  return stage !== 'offer' && stage !== 'rejected'
}

/**
 * 面接リンクがプロバイダの正規ホストの https URL か。
 * サーバーでも同じ検証をしている。画面では入力の早期の案内と、参加ボタンを出す前の再確認に使う。
 */
export function isAllowedMeetingUrl(provider: MeetingProvider, raw: string): boolean {
  if (!raw || raw.length > 512) return false
  let u: URL
  try {
    u = new URL(raw)
  } catch {
    return false
  }
  if (u.protocol !== 'https:' || u.username || u.password || u.port) return false
  if (!MEETING_PATH_PATTERNS[provider].test(u.pathname)) return false
  const host = u.hostname.toLowerCase()
  if (!/^[a-z0-9.-]+$/.test(host)) return false
  if (provider === 'zoom') return host === 'zoom.us' || host.endsWith('.zoom.us')
  return host === 'meet.google.com'
}

export function formatInterviewAt(value: string): string {
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return '—'
  return formatDateTime(d, {
    year: 'numeric',
    month: 'numeric',
    day: 'numeric',
    weekday: 'short',
    hour: '2-digit',
    minute: '2-digit',
  })
}

/**
 * 面接の段階（一次・二次・最終）と、企業の募集職種を面接の候補にする処理（SOCAIAGENT-853）。
 * 段階はサーバーで列挙値だけ受け、不明な値は「指定なし」として従来どおりの質問になる。
 */
import type { Position } from './types'

export type InterviewStage = 'first' | 'second' | 'final'

/** 画面に出す順。予定画面の段階名（1次面接など）と対応させる */
export const INTERVIEW_STAGES: { id: InterviewStage; label: string; scheduleStage: string }[] = [
  { id: 'first', label: '一次面接', scheduleStage: '1次面接' },
  { id: 'second', label: '二次面接', scheduleStage: '2次面接' },
  { id: 'final', label: '最終面接', scheduleStage: '最終面接' },
]

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

/**
 * 予定（/api/schedule の応答）から、その会社の次の面接の段階を返す。無ければ ''（指定なし）。
 * 対象は今日（ローカル時刻の0時）以降の予定。当日の面接は、時刻を過ぎていても使う。
 * 書類選考や内定など面接以外の段階は使わない。
 * 会社名は前後の空白を除いた完全一致だけで照合する。予定の会社名は学生の自由入力なので、
 * 「株式会社」の有無や表記ゆれがあると一致せず、その場合は指定なし（学生が選ぶ）になる。
 */
export function stageFromSchedule(events: unknown, companyName: string, now: Date = new Date()): InterviewStage | '' {
  const name = companyName.trim()
  if (!name || !Array.isArray(events)) return ''
  const startOfToday = new Date(now)
  startOfToday.setHours(0, 0, 0, 0)
  let best: { at: number; stage: InterviewStage } | null = null
  for (const ev of events) {
    if (!isRecord(ev) || typeof ev.company_name !== 'string' || ev.company_name.trim() !== name) continue
    const stage = INTERVIEW_STAGES.find((s) => s.scheduleStage === ev.stage)?.id
    const at = typeof ev.scheduled_at === 'string' ? Date.parse(ev.scheduled_at) : NaN
    if (!stage || !Number.isFinite(at) || at < startOfToday.getTime()) continue
    if (!best || at < best.at) best = { at, stage }
  }
  return best?.stage ?? ''
}

export type CompanyJobPosition = { id: number; title: string }

/** /api/companies/:id/job-positions の応答から職種名を取り出す。形が違えば空（従来の候補だけにする） */
export function parseCompanyJobPositions(raw: unknown): CompanyJobPosition[] {
  if (!isRecord(raw) || !Array.isArray(raw.positions)) return []
  const seen = new Set<string>()
  const out: CompanyJobPosition[] = []
  for (const p of raw.positions) {
    if (!isRecord(p) || typeof p.id !== 'number' || typeof p.title !== 'string') continue
    const title = p.title.trim()
    if (!title || seen.has(title)) continue
    seen.add(title)
    out.push({ id: p.id, title })
  }
  return out
}

/** 企業の募集職種を、面接の職種（Position）として扱える形にする。質問数は標準の職種に合わせる */
export function toCompanyPosition(job: CompanyJobPosition, category: Position['category']): Position {
  return { id: `job-${job.id}`, title: job.title, department: 'この企業の募集職種', icon: '🏢', questions: 7, category }
}

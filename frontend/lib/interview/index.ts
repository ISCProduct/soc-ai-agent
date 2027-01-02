import { formatDate, formatDateTime } from '@/lib/i18n/format'
import { authService } from '../auth/index'
import { fetchAndReadWithTimeout, fetchWithTimeout, LIST_FETCH_TIMEOUT_MS } from '../fetch-timeout'
import { UserFacingApiError } from '../user-facing-error'
import { extractApiErrorMessage, InterviewCapacityError } from '../interview/utils'

/** 発話保存のタイムアウト。再試行前提なので一覧系より短くする（#1476） */
const UTTERANCE_FETCH_TIMEOUT_MS = 8_000

const DEFAULT_INTERVIEW_MAX_MINUTES = 30
const DEFAULT_INTERVIEW_QUESTION_DURATION_SECONDS = 180

export type InterviewSession = {
  id: number
  user_id: number
  status: string
  language: string
  started_at?: string
  ended_at?: string
  estimated_cost_usd: number
  template_version: string
  created_at: string
  updated_at: string
  /** 練習した企業名と職種（SOCAIAGENT-1017）。企業を選ばずに練習した記録・古い記録では空 */
  company_name?: string
  position?: string
  /** レポート生成の進捗（SOCAIAGENT-652）。旧バックエンドでは返らない */
  report_stage?: 'queued' | 'loading' | 'generating' | 'saving' | 'done' | 'failed'
  report_percent?: number
  report_failed_reason?: string | null
  report_progress_at?: string | null
}

export const INTERVIEW_LANGUAGES = [
  { code: 'ja', label: '日本語' },
  { code: 'en', label: 'English' },
  { code: 'zh', label: '中文（简体）' },
  { code: 'ko', label: '한국어' },
  { code: 'fr', label: 'Français' },
  { code: 'es', label: 'Español' },
  { code: 'de', label: 'Deutsch' },
  { code: 'pt', label: 'Português' },
  { code: 'it', label: 'Italiano' },
  { code: 'ar', label: 'العربية' },
  { code: 'ru', label: 'Русский' },
  { code: 'hi', label: 'हिन्दी' },
  { code: 'th', label: 'ภาษาไทย' },
  { code: 'vi', label: 'Tiếng Việt' },
  { code: 'id', label: 'Bahasa Indonesia' },
  { code: 'tr', label: 'Türkçe' },
] as const

export type InterviewLanguageCode = (typeof INTERVIEW_LANGUAGES)[number]['code'] | string

export type InterviewUtterance = {
  id: number
  session_id: number
  role: 'user' | 'ai'
  text: string
  created_at: string
}

export type StudentVideo = {
  id: number
  status: string
  mime_type: string
  uploaded_at?: string
}

export type ReviewCue = {
  utterance_id: number
  role: string
  offset_seconds: number | null
}

export type InterviewPlayback = {
  videos: StudentVideo[]
  cues: ReviewCue[]
  anchor: string
}

export type TeacherReport = {
  overall_comment: string
  detailed_evidence: Record<string, string>
  coaching_points: string[]
  strengths_for_teacher: string[]
  next_steps: string[]
}

export type InterviewReport = {
  session_id: number
  summary_text: string
  scores_json: string
  evidence_json: string
  evidence_utterance_ids_json?: string | null
  strengths_json?: string
  improvements_json?: string
  teacher_report_json?: string  // 教員のみ返却
  /** 質問の種類ごとの評価（SOCAIAGENT-610）。この機能より前のレポートは null */
  category_breakdown_json?: string | null
  created_at: string
  updated_at: string
}

export type InterviewDetail = {
  session: InterviewSession
  utterances: InterviewUtterance[]
  report?: InterviewReport
}

/**
 * 学生に見せる面接の記録の呼び名（SOCAIAGENT-1017）。内部の ID は出さず、企業名・職種で見分ける。
 * 企業名も職種も無い記録（企業を選ばずに練習した・古い記録）は「面接練習」。日時は呼び出し側で並べる。
 */
export function interviewSessionTitle(session: Pick<InterviewSession, 'company_name' | 'position'>): string {
  const company = session.company_name?.trim()
  const position = session.position?.trim()
  if (company && position) return `${company}・${position}の練習`
  if (company || position) return `${company || position}の練習`
  return '面接練習'
}

/**
 * 推移グラフの横軸の文字（SOCAIAGENT-1017）。内部の ID ではなく日付（日本時間の M/D）で出す。
 * 同じ日の練習が複数あるときは、見分けられるよう時刻も付ける。日時が読めない点は「—」。
 */
export function interviewTrendAxisLabels(points: Array<Pick<InterviewTrendPoint, 'created_at'>>): string[] {
  const valid = (iso: string) => iso !== '' && !Number.isNaN(new Date(iso).getTime())
  // 年をまたぐ履歴だけ年も付ける（同じ月日を見分けるため）。1 年に収まるなら月/日だけ。
  const years = new Set(points.filter((p) => valid(p.created_at)).map((p) => formatDate(p.created_at, { year: 'numeric', timeZone: 'Asia/Tokyo' })))
  const withYear = years.size > 1
  const day = (iso: string) =>
    formatDate(iso, { ...(withYear ? { year: 'numeric' as const } : {}), month: 'numeric', day: 'numeric', timeZone: 'Asia/Tokyo' })
  const days = points.map((p) => (valid(p.created_at) ? day(p.created_at) : null))
  const perDay = new Map<string, number>()
  for (const d of days) if (d) perDay.set(d, (perDay.get(d) ?? 0) + 1)
  return points.map((p, i) => {
    const d = days[i]
    if (!d) return '—'
    if ((perDay.get(d) ?? 0) < 2) return d
    const time = formatDateTime(p.created_at, { hour: '2-digit', minute: '2-digit', timeZone: 'Asia/Tokyo' })
    return `${d} ${time}`
  })
}

/**
 * 回ごとの比較で選ぶ回の呼び名（SOCAIAGENT-1017）。内部の ID は出さず、日本時間の日時で見分ける。
 * 同じ分に終わった回が複数あるときは秒まで出す。秒まで同じなら、古い順に「（n 回目）」を足す。
 * 日時が読めない回は「日時不明」。
 */
export function interviewComparisonLabels(points: Array<Pick<InterviewTrendPoint, 'created_at'>>): string[] {
  const base: Intl.DateTimeFormatOptions = { year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', timeZone: 'Asia/Tokyo' }
  const valid = (iso: string) => iso !== '' && !Number.isNaN(new Date(iso).getTime())
  const countOf = (labels: string[]) => {
    const counts = new Map<string, number>()
    for (const label of labels) counts.set(label, (counts.get(label) ?? 0) + 1)
    return counts
  }
  const byMinute = points.map((p) => (valid(p.created_at) ? formatDateTime(p.created_at, base) : '日時不明'))
  const minuteCounts = countOf(byMinute)
  const bySecond = points.map((p, i) =>
    (minuteCounts.get(byMinute[i]) ?? 0) > 1 && valid(p.created_at)
      ? formatDateTime(p.created_at, { ...base, second: '2-digit' })
      : byMinute[i],
  )
  const secondCounts = countOf(bySecond)
  const seen = new Map<string, number>()
  return bySecond.map((label) => {
    if ((secondCounts.get(label) ?? 0) < 2) return label
    const n = (seen.get(label) ?? 0) + 1
    seen.set(label, n)
    return `${label}（${n} 回目）`
  })
}

export type InterviewTrendPoint = {
  session_id: number
  created_at: string
  logic: number | null
  specificity: number | null
  ownership: number | null
  communication: number | null
  enthusiasm: number | null
}

export type AxisScoreDelta = {
  axis: string
  label: string
  base: number | null
  target: number | null
  delta: number | null
  direction: 'improved' | 'declined' | 'unchanged' | 'unavailable'
  change_label: string
}

export type AxisComparisonResult = {
  base_session_id: number
  target_session_id: number
  axes: AxisScoreDelta[]
}

export type PhraseSuggestion = {
  original: string
  suggestions: string[]
}

/**
 * 面接APIの共通 fetch。**必ずタイムアウトを付ける**（#1514）。
 *
 * 以前は `timeoutMs` 省略時に素の `fetch` へ落ちていた。半開きの接続で固まると
 * 呼び出し側の await が解決しない。特に `finishSession` は
 * `useInterviewSession.handleStop` が待ってから `startReportPolling` を呼ぶため、
 * ここで止まるとポーリングが永久に始まらず、画面は「レポートを生成中」のまま
 * 失敗も表示されない（会場Wi-Fiで現実的に起きる）。
 *
 * 既定値を入れて「無期限」を選べないようにする。`timeoutMs` は短くしたいときだけ
 * 渡す。打ち切った場合でも、finishSession の失敗は `finishFailed` でレポート画面に
 * 再試行UIが出るので回復手段はある。
 */
async function interviewFetch(
  input: string,
  init?: RequestInit,
  timeoutMs: number = LIST_FETCH_TIMEOUT_MS,
): Promise<Response> {
  const headers = new Headers(init?.headers)
  const authHeaders = authService.getUserFetchHeaders()
  Object.entries(authHeaders).forEach(([k, v]) => headers.set(k, v))
  const next = { ...init, headers }
  return fetchWithTimeout(input, next, timeoutMs)
}

export const interviewApi = {
  async createSession(userId: number, language = 'ja', interviewerGender?: string): Promise<InterviewSession> {
    const res = await interviewFetch(`/api/bff/interviews`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ user_id: userId, language, interviewer_gender: interviewerGender }),
    })
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
    return res.json()
  },

  async startSession(sessionId: number, userId: number): Promise<InterviewSession> {
    const res = await interviewFetch(`/api/bff/interviews/${sessionId}/start`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ user_id: userId }),
    })
    if (!res.ok) {
      const body = await res.text()
      // 429 はレート制限・AI予算でも返るため、同時数の上限はコードで見分ける
      if (res.status === 429 && body.includes('"INTERVIEW_CAPACITY_FULL"')) throw new InterviewCapacityError()
      throw new Error(extractApiErrorMessage(body))
    }
    return res.json()
  },

  async finishSession(sessionId: number, userId: number): Promise<InterviewSession> {
    const res = await interviewFetch(`/api/bff/interviews/${sessionId}/finish`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ user_id: userId }),
    })
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
    return res.json()
  },

  /**
   * ページを離れるとき（pagehide）に面接を終了させる（SOCAIAGENT-1061）。
   * keepalive でページが閉じても送り切る。認証は Cookie を middleware が X-User-Token に載せ替えるので、
   * 同一オリジンで Cookie を送る。sendBeacon はヘッダーを付けられないので使わない。
   * 応答は待たない（離脱中は受け取れない）。届かなかった分はサーバーの定期処理が閉じる。
   */
  finishSessionKeepalive(sessionId: number, userId: number): void {
    const headers = new Headers(authService.getUserFetchHeaders())
    headers.set('Content-Type', 'application/json')
    fetch(`/api/bff/interviews/${sessionId}/finish`, {
      method: 'POST',
      keepalive: true,
      credentials: 'same-origin',
      headers,
      body: JSON.stringify({ user_id: userId }),
    }).catch(() => {})
  },

  /**
   * 学生の発話を保存する。半開きの接続で固まると面接ターンごと止まるため、必ずタイムアウトを付ける。
   * サーバーが受け付けるのは role=user だけ(#1969)。面接官の発話は /start-turn・/turn の中で
   * サーバーが保存する。
   * 失敗は呼び出し側（saveUtteranceWithRetry）が再試行し、駄目ならUIに出す（#1476）。
   *
   * clientUtteranceId は発話ごとに1つだけ発行し、再試行でも同じ値を送ること。
   * タイムアウトや応答のロストは「保存できたかどうか分からない」失敗なので、
   * この ID をサーバー側の一意制約に当てて二重保存を防ぐ。
   */
  async saveUtterance(sessionId: number, userId: number, role: 'user', text: string, clientUtteranceId: string): Promise<void> {
    const res = await interviewFetch(`/api/bff/interviews/${sessionId}/utterances`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ user_id: userId, role, text, client_utterance_id: clientUtteranceId }),
    }, UTTERANCE_FETCH_TIMEOUT_MS)
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
  },

  /**
   * 未生成のレポートの生成ジョブを再投入する(#1476)。
   * 生成ジョブは再試行を使い切ると失われ、終了APIは終了済みセッションを再キューしないため、
   * ポーリングがタイムアウト/失敗した後の回復手段はこれだけ。
   * 失敗しても呼び出し側はポーリングを続けるので、ここでは投げっぱなしにしない（呼び出し側で握る）。
   */
  async regenerateReport(sessionId: number, userId: number): Promise<void> {
    const res = await interviewFetch(`/api/bff/interviews/${sessionId}/report/regenerate`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ user_id: userId }),
    })
    // 400（未終了）を呼び出し側が status で見分けられるようにする（SOCAIAGENT-1064）
    if (!res.ok) throw new UserFacingApiError(extractApiErrorMessage(await res.text()), res.status)
  },

  async listPlayback(sessionId: number): Promise<InterviewPlayback> {
    const res = await interviewFetch(`/api/bff/interviews/${sessionId}/videos`, undefined, LIST_FETCH_TIMEOUT_MS)
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
    return (await res.json()) as InterviewPlayback
  },

  async videoPlaybackURL(sessionId: number, videoId: number): Promise<{ url: string; expires_at: string }> {
    const res = await interviewFetch(`/api/bff/interviews/${sessionId}/videos/${videoId}/url`, undefined, LIST_FETCH_TIMEOUT_MS)
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
    return (await res.json()) as { url: string; expires_at: string }
  },

  async getDetail(sessionId: number, userId: number): Promise<InterviewDetail> {
    // 教員用レポートを返すかはサーバーが認証済みユーザーの実ロールで決める(#1814)。
    // クライアントから role は送らない。
    const res = await interviewFetch(`/api/bff/interviews/${sessionId}`, undefined, LIST_FETCH_TIMEOUT_MS)
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
    return res.json()
  },

  async getReport(sessionId: number, userId: number): Promise<InterviewReport | null> {
    const res = await interviewFetch(`/api/bff/interviews/${sessionId}/report`)
    if (res.status === 404) return null
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
    return res.json()
  },

  async listSessions(userId: number, page = 1, limit = 20): Promise<{ sessions: InterviewSession[]; total: number }> {
    const res = await interviewFetch(`/api/bff/interviews?page=${page}&limit=${limit}`, undefined, LIST_FETCH_TIMEOUT_MS)
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
    return res.json()
  },

  async getRealtimeSessionInfo(): Promise<{ session_minutes: number; realtime_experiment: boolean }> {
    const res = await interviewFetch(`/api/bff/realtime/session-info`)
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
    const data = await res.json() as { session_minutes?: number; realtime_experiment?: boolean }
    return { session_minutes: data.session_minutes ?? 10, realtime_experiment: data.realtime_experiment === true }
  },

  async createRealtimeCall(body: {
    interview_id: number
    sdp: string
    company_name: string
    company_reading: string
    position: string
    company_info: string
    company_id: number
    company_type: string
    total_questions: number
    stage: string
    resume_reference: boolean
    question_hints: string[]
  }): Promise<string> {
    const res = await interviewFetch(`/api/bff/realtime/call`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }, 30_000)
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
    const data = await res.json() as { sdp?: string }
    if (!data.sdp) throw new Error('面接の音声接続を開始できませんでした。')
    return data.sdp
  },

  async saveRealtimeUtterance(sessionId: number, body: {
    role: 'user' | 'ai'
    text: string
    client_utterance_id: string
    company_name: string
    company_reading: string
    position: string
    company_info: string
    company_id: number
    company_type: string
    total_questions: number
  }): Promise<{ text: string; instructions?: string; question_category?: string; is_deepening?: boolean; total_questions?: number }> {
    const headers = new Headers({ 'Content-Type': 'application/json' })
    Object.entries(authService.getUserFetchHeaders()).forEach(([k, v]) => headers.set(k, v))
    // ヘッダー受信後に本文が止まっても、回答待ちが残らないようにする。
    return fetchAndReadWithTimeout(`/api/bff/interviews/${sessionId}/realtime-utterance`, {
      method: 'POST',
      headers,
      body: JSON.stringify(body),
    }, 15_000, async (res) => {
      if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
      return res.json()
    })
  },

  async createRealtimeToken(userId: number, interviewId: number): Promise<string> {
    const res = await interviewFetch(`/api/bff/realtime/token`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ user_id: userId, interview_id: interviewId }),
    })
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
    const data = await res.json()
    return data.client_secret
  },

  async getPhraseSuggestions(sessionId: number, userId: number): Promise<PhraseSuggestion[]> {
    const res = await interviewFetch(`/api/bff/interviews/${sessionId}/phrase-suggestions`, undefined, LIST_FETCH_TIMEOUT_MS)
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
    const data = await res.json()
    return data.suggestions as PhraseSuggestion[]
  },

  async getTrend(userId: number, limit = 0): Promise<InterviewTrendPoint[]> {
    const params = limit > 0 ? `?limit=${limit}` : ''
    const res = await interviewFetch(`/api/bff/interviews/trend${params}`, undefined, LIST_FETCH_TIMEOUT_MS)
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
    const data = await res.json()
    return data.points as InterviewTrendPoint[]
  },

  async compareAxes(baseSessionId: number, targetSessionId: number): Promise<AxisComparisonResult> {
    const params = new URLSearchParams({
      base: String(baseSessionId),
      target: String(targetSessionId),
    })
    const res = await interviewFetch(`/api/bff/interviews/axis-comparison?${params}`, undefined, LIST_FETCH_TIMEOUT_MS)
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
    return (await res.json()) as AxisComparisonResult
  },

  async sendReportEmail(sessionId: number, userId: number): Promise<{ message: string }> {
    const res = await interviewFetch(`/api/bff/interviews/${sessionId}/send-report`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ user_id: userId }),
    })
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
    return res.json()
  },

  /**
   * 録画をブラウザから S3 へ直接送る（SOCAIAGENT-830）。
   * 1) 署名付き URL をもらう → 2) S3 へ PUT（進捗は onProgress）→ 3) 届いたことを backend に確かめさせる。
   * S3 への PUT にはログインのヘッダを付けない（署名付き URL だけで認可される）。
   */
  async uploadVideo(
    sessionId: number,
    blob: Blob,
    onProgress?: (percent: number) => void,
  ): Promise<{ video_id: number; status: string }> {
    // 送り先のバケットが CSP に入っていない環境（ビルド時に未設定）では、ブラウザが S3 への送信を拒否する。
    // その場合は従来どおりサーバー経由で送る。旧経路はこの切り替えが全環境で済んだら消す。
    if (!process.env.NEXT_PUBLIC_VIDEO_UPLOAD_ORIGIN) {
      return atStage('legacy', async () => {
        const form = new FormData()
        form.append('video', blob, `interview_${sessionId}.webm`)
        const text = await sendWithProgress('POST', `/api/bff/interviews/${sessionId}/upload-video`, authService.getUserFetchHeaders(), form, onProgress)
        return JSON.parse(text) as { video_id: number; status: string }
      })
    }
    // MediaRecorder の型は "video/webm;codecs=vp9,opus" のように付くので、基本の形式だけを申告する
    const mimeType = blob.type.split(';')[0].trim() || 'video/webm'
    const upload = await atStage('begin', async () => {
      const res = await interviewFetch(`/api/bff/interviews/${sessionId}/videos/uploads`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ size_bytes: blob.size, mime_type: mimeType }),
      })
      if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
      return (await res.json()) as { video_id: number; upload_url: string; content_type: string }
    })

    // 署名に含めた形式と一致させる（違うと S3 が 403 を返す）。ログインのヘッダは付けない
    await atStage('put', () => sendWithProgress('PUT', upload.upload_url, { 'Content-Type': upload.content_type }, blob, onProgress))

    return atStage('complete', async () => {
      const complete = () => interviewFetch(`/api/bff/interviews/${sessionId}/videos/${upload.video_id}/complete`, { method: 'POST' })
      let done = await complete()
      if (done.status === 409) {
        // S3 の反映待ち。少し待って1回だけやり直す（届かなければサーバーの拾い直しが確定させる）
        await new Promise((r) => setTimeout(r, VIDEO_COMPLETE_RETRY_MS))
        done = await complete()
      }
      // まだ届いていないだけなら、後でサーバーの拾い直しが done にし得る。残らなかった録画と分けて数える
      if (done.status === 409) throw new VideoUploadError('complete_pending', new Error(extractApiErrorMessage(await done.text())))
      if (!done.ok) throw new Error(extractApiErrorMessage(await done.text()))
      return (await done.json()) as { video_id: number; status: string }
    })
  },
}

const VIDEO_COMPLETE_RETRY_MS = 3_000

/** 録画の送信のどこで失敗したか。本番で録画が残らない原因を段階ごとに数えるために使う（SOCAIAGENT-843）。 */
export type VideoUploadStage = 'legacy' | 'begin' | 'put' | 'complete' | 'complete_pending'

export class VideoUploadError extends Error {
  constructor(readonly stage: VideoUploadStage, cause: unknown) {
    super(cause instanceof Error ? cause.message : String(cause), { cause })
    this.name = 'VideoUploadError'
  }
}

async function atStage<T>(stage: VideoUploadStage, run: () => Promise<T>): Promise<T> {
  try {
    return await run()
  } catch (err) {
    throw err instanceof VideoUploadError ? err : new VideoUploadError(stage, err)
  }
}

function sendWithProgress(
  method: string,
  url: string,
  headers: Record<string, string>,
  body: Blob | FormData,
  onProgress?: (percent: number) => void,
): Promise<string> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open(method, url)
    Object.entries(headers).forEach(([k, v]) => xhr.setRequestHeader(k, v))
    if (onProgress) {
      xhr.upload.onprogress = (e) => {
        if (e.lengthComputable) onProgress(Math.round((e.loaded / e.total) * 100))
      }
    }
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) resolve(xhr.responseText)
      else reject(new Error(`アップロードに失敗しました (HTTP ${xhr.status})`))
    }
    xhr.onerror = () => reject(new Error('ネットワークエラーが発生しました。接続を確認してください'))
    xhr.ontimeout = () => reject(new Error('アップロードがタイムアウトしました'))
    xhr.timeout = 30 * 60 * 1000 // 30分
    xhr.send(body)
  })
}

export const interviewLimits = {
  maxMinutes: Number(process.env.NEXT_PUBLIC_INTERVIEW_MAX_MINUTES || DEFAULT_INTERVIEW_MAX_MINUTES),
  questionDurationSeconds: Number(process.env.NEXT_PUBLIC_INTERVIEW_QUESTION_DURATION_SECONDS || DEFAULT_INTERVIEW_QUESTION_DURATION_SECONDS),
}

import { authService } from '../auth/index'
import { fetchWithTimeout, LIST_FETCH_TIMEOUT_MS } from '../fetch-timeout'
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
    if (!res.ok) throw new Error(extractApiErrorMessage(await res.text()))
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

  uploadVideo(
    sessionId: number,
    userId: number,
    blob: Blob,
    onProgress?: (percent: number) => void,
  ): Promise<{ video_id: number; status: string }> {
    return new Promise((resolve, reject) => {
      void (async () => {
        try {
                } catch (e) {
          reject(e instanceof Error ? e : new Error(String(e)))
          return
        }

      const form = new FormData()
      form.append('user_id', String(userId))
      form.append('video', blob, `interview_${sessionId}.webm`)

      const xhr = new XMLHttpRequest()
      xhr.open('POST', `/api/bff/interviews/${sessionId}/upload-video`)
      const userHeaders = authService.getUserFetchHeaders()
      Object.entries(userHeaders).forEach(([k, v]) => xhr.setRequestHeader(k, v))

      if (onProgress) {
        xhr.upload.onprogress = (e) => {
          if (e.lengthComputable) {
            onProgress(Math.round((e.loaded / e.total) * 100))
          }
        }
      }

      xhr.onload = () => {
        if (xhr.status >= 200 && xhr.status < 300) {
          resolve(JSON.parse(xhr.responseText))
        } else {
          reject(new Error(xhr.responseText || `アップロードに失敗しました (HTTP ${xhr.status})`))
        }
      }
      xhr.onerror = () => reject(new Error('ネットワークエラーが発生しました。接続を確認してください'))
      xhr.ontimeout = () => reject(new Error('アップロードがタイムアウトしました'))
      xhr.timeout = 30 * 60 * 1000 // 30分
      xhr.send(form)
      })()
    })
  },
}

export const interviewLimits = {
  maxMinutes: Number(process.env.NEXT_PUBLIC_INTERVIEW_MAX_MINUTES || DEFAULT_INTERVIEW_MAX_MINUTES),
  questionDurationSeconds: Number(process.env.NEXT_PUBLIC_INTERVIEW_QUESTION_DURATION_SECONDS || DEFAULT_INTERVIEW_QUESTION_DURATION_SECONDS),
}

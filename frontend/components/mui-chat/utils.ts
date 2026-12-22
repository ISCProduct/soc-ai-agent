import type { ChoiceOption, Message } from './types'

export const makeMessageId = () => `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`

/**
 * 最初に出すメッセージ。職種の例は列挙しない。
 * この直後にクイック選択のチップ(JOB_QUICK_OPTIONS)が並ぶため、
 * 文中に別の職種リストを置くと選べない候補を見せることになる。
 */
/**
 * 最初の案内。
 *
 * 旧文は「IT業界専門のキャリアエージェントです」と名乗るだけで、
 * AI が応答していることを書いていなかった。人と話していると受け取られうる。
 * NN/g は、人でなくボットだと率直に示すことと、
 * できることの範囲を明示的に限ることを勧めている
 * （何でも答えようとするものは結局どれも上手くこなせない）。
 *
 * できないことを書くのは不親切に見えるが、
 * 書かない方が「聞いたのに答えてくれない」という失望を生む。
 * 進路相談の宛先を先に示しておくほうが、学生は迷わない。
 *
 * 長くしすぎない。会話型は一度に少ししか表示できないため、
 * 冒頭が長いと最初の質問まで辿り着く前に読み飛ばされる。
 */
export const INITIAL_GREETING =
  'このチャットはAIが自動で応答します。\n\n答えていくと、希望に近い企業を探せるようになります。答えた内容に合わせて次の質問が変わり、傾向が判定できるまで続きます。\n\nこのチャットでできないのは、選考の合否を決めることと、企業への応募です。進路の相談は先生にお願いします。\n\nまず、どんな仕事に興味がありますか？下のボタンから選ぶか、入力してください。'

/**
 * アシスタント応答から A)/1) 形式の選択肢を抽出する。
 * 空行はスキップ。記号正規化は lib/chat-choices 側で行う。
 */
export function extractChoices(content: string): ChoiceOption[] {
  const lines = content.split('\n')
  const choices: ChoiceOption[] = []
  for (const line of lines) {
    const trimmedLine = line.trim()
    if (!trimmedLine) {
      continue
    }
    let match = trimmedLine.match(/^([A-E])\)\s*(.+)$/)
    if (!match) {
      match = trimmedLine.match(/^([A-E])[：、.．]\s*(.+)$/)
    }
    if (match) {
      choices.push({ value: match[1], label: match[1], text: match[2].trim() })
      continue
    }
    match = trimmedLine.match(/^(\d+)[\.\)．]\s*(.+)$/)
    if (match) {
      choices.push({ value: match[1], label: match[1], text: match[2].trim() })
    }
  }
  return choices
}

export const JOB_QUICK_OPTIONS = [
  '開発系エンジニア',
  'インフラエンジニア',
  '両方に興味がある',
  'まだ決めていない',
] as const

/** チャット画面のアクセント（サイドバーと同じブランドオレンジ） */
/**
 * ブランドの橙（ロゴと同じ #ec5b13）。
 *
 * 文字を載せない装飾にだけ使う。白地に対して 3.46:1 しかなく、
 * 文字色や「白文字を載せる塗り」にすると WCAG AA(4.5:1)を満たさない。
 * 非文字UI（進捗バーの塗りなど）は 3:1 でよいのでここだけに留める。
 */
/**
 * チャット本文の文字数の上限（SOCAIAGENT-702）。
 * バックエンドの chat.MaxChatMessageRunes と同じ値にすること（超えるとサーバーが 400 を返す）。
 */
export const CHAT_MESSAGE_MAX_CHARS = 2000

/** サーバーと同じく、コードポイント（Go のルーン）単位で数える。絵文字も1字。 */
export function countChatChars(text: string): number {
  return Array.from(text).length
}

export const CHAT_BRAND = '#ec5b13'

/**
 * 文字・塗り・罫線に使う色。学生テーマの primary（Wong の色覚セーフ青）。
 *
 * 以前は上の橙を吹き出しの塗りと「終了」ボタンの文字色に使っており、
 * どちらもコントラスト不足だった。白文字を載せて 5.19:1。
 */
export const CHAT_ACCENT = '#0072B2'
export const CHAT_ACCENT_HOVER = '#005B8E'

export const CHAT_WARN_EDGE = '#E69F00'
export const CHAT_WARN_TEXT = '#946200'
export const CHAT_STOP_EDGE = '#D55E00'
export const CHAT_STOP_TEXT = '#99370A'

/**
 * 選択肢行（A) / 1. など）を本文から除き、バブルとボタンの二重表示を防ぐ。
 */
export function stripChoiceLines(content: string): string {
  const kept = content.split('\n').filter((line) => {
    const trimmed = line.trim()
    if (!trimmed) return true
    if (/^([A-E])\)\s*.+$/.test(trimmed)) return false
    if (/^([A-E])[：、.．]\s*.+$/.test(trimmed)) return false
    if (/^(\d+)[\.\)．]\s*.+$/.test(trimmed)) return false
    return true
  })
  return kept.join('\n').replace(/\n{3,}/g, '\n\n').trim()
}

/**
 * ヘッダー進捗をサイドバーと同じ「想定総質問数」ベースで計算する。
 * asked ベースだと途中で 100% に見える問題を避ける。
 */
export function computeProgressTotals(args: {
  phases: { questions_asked?: number; valid_answers?: number; min_questions?: number; max_questions?: number }[] | null
  questionCount: number
  totalQuestions: number
  /** サーバーが返す「判定の進み具合」（0〜100）。あれば、質問数ではなくこれを割合にする（SOCAIAGENT-668） */
  judgmentPercent?: number | null
}): { valid: number; required: number; percent: number } {
  const totals = computeQuestionTotals(args)
  if (typeof args.judgmentPercent === 'number') {
    return { ...totals, percent: Math.min(100, Math.max(0, Math.round(args.judgmentPercent))) }
  }
  return totals
}

function computeQuestionTotals(args: {
  phases: { questions_asked?: number; valid_answers?: number; min_questions?: number; max_questions?: number }[] | null
  questionCount: number
  totalQuestions: number
}): { valid: number; required: number; percent: number } {
  const totalFallback = Math.max(1, args.totalQuestions || 15)
  if (args.phases && args.phases.length > 0) {
    let valid = 0
    let required = 0
    for (const phase of args.phases) {
      valid += phase.valid_answers || 0
      const need =
        (phase.max_questions && phase.max_questions > 0
          ? phase.max_questions
          : phase.min_questions) || 0
      required += need
    }
    if (required <= 0) required = totalFallback
    return {
      valid,
      required,
      percent: Math.min(100, Math.round((valid / required) * 100)),
    }
  }
  return {
    valid: args.questionCount,
    required: totalFallback,
    percent: Math.min(100, Math.round((args.questionCount / totalFallback) * 100)),
  }
}

/**
 * メッセージ一覧の自動スクロールを「下部付近にいるときだけ」許可する。
 */
export function shouldAutoScrollToBottom(args: {
  scrollHeight: number
  scrollTop: number
  clientHeight: number
  thresholdPx?: number
}): boolean {
  const threshold = args.thresholdPx ?? 120
  const distanceFromBottom = args.scrollHeight - args.scrollTop - args.clientHeight
  return distanceFromBottom <= threshold
}

/** 接続エラーで送れなかった文章を、エラー画面から戻ったときに入力欄へ戻すための sessionStorage のキー（#2213） */
export const CHAT_UNSENT_DRAFT_KEY = 'chatUnsentDraft'

/**
 * 送れなかった文章を、書いた利用者の ID と一緒に取っておく（#2213）。
 * 学校の共用 PC で、同じタブに別の学生がログインしても、前の学生の文章を戻さないようにするため。
 */
export function saveUnsentDraft(storage: Pick<Storage, 'setItem'>, text: string, userId: number | null | undefined): void {
  if (userId == null) return
  storage.setItem(CHAT_UNSENT_DRAFT_KEY, JSON.stringify({ text, userId }))
}

/**
 * 取っておいた文章を取り出す。書いた利用者が今の利用者と同じときだけ返す。
 * 取っておいた分は、返すかどうかにかかわらず消す（別の利用者の文章をタブに残さない）。
 */
export function takeUnsentDraft(
  storage: Pick<Storage, 'getItem' | 'removeItem'>,
  userId: number | null | undefined,
): string | null {
  const raw = storage.getItem(CHAT_UNSENT_DRAFT_KEY)
  if (raw == null) return null
  storage.removeItem(CHAT_UNSENT_DRAFT_KEY)
  if (userId == null) return null
  try {
    const draft: unknown = JSON.parse(raw)
    if (
      draft &&
      typeof draft === 'object' &&
      typeof (draft as { text?: unknown }).text === 'string' &&
      (draft as { userId?: unknown }).userId === userId
    ) {
      return (draft as { text: string }).text
    }
  } catch {
    // 形式の違うもの（利用者の ID が無いものなど）は戻さない
  }
  return null
}

/**
 * チャット終了時（ログアウトを含む）にセッション ID とメッセージ／キャッシュを削除する。
 * sessionId は remove 前に取得する（先に消すと chat_cache_ が残る）。
 * 送れなかった文章（CHAT_UNSENT_DRAFT_KEY）も消す。共用 PC で次の利用者の入力欄に出さないため（#2213 のレビュー）。
 */
export function clearChatSessionOnEnd(storage: {
  sessionStorage: Pick<Storage, 'getItem' | 'removeItem'>
  localStorage: Pick<Storage, 'removeItem'>
}): void {
  const currentSessionId = storage.sessionStorage.getItem('chatSessionId')
  if (currentSessionId) {
    storage.localStorage.removeItem(`chat_cache_${currentSessionId}`)
    storage.sessionStorage.removeItem(jobCategoryStorageKey(currentSessionId))
  }
  storage.sessionStorage.removeItem('chatSessionId')
  storage.sessionStorage.removeItem('chatMessages')
  storage.sessionStorage.removeItem(CHAT_UNSENT_DRAFT_KEY)
  storage.localStorage.removeItem('chatMessages')
  storage.localStorage.removeItem('chat_session_id')
}

export function jobCategoryStorageKey(sessionId: string): string {
  return `chat_job_category_id_${sessionId}`
}

export function readStoredJobCategoryId(
  sessionId: string,
  storage: Pick<Storage, 'getItem'> = sessionStorage,
): number {
  if (!sessionId) return 0
  const raw = storage.getItem(jobCategoryStorageKey(sessionId))
  const n = raw ? Number(raw) : 0
  return Number.isFinite(n) && n > 0 ? n : 0
}

export function writeStoredJobCategoryId(
  sessionId: string,
  jobCategoryId: number,
  storage: Pick<Storage, 'setItem' | 'removeItem'> = sessionStorage,
): void {
  if (!sessionId) return
  const key = jobCategoryStorageKey(sessionId)
  if (jobCategoryId > 0) {
    storage.setItem(key, String(jobCategoryId))
  } else {
    storage.removeItem(key)
  }
}

/** Ctrl+Enter / ⌘+Enter で送信。Enter 単独は改行。 */
export function shouldSendChatOnKeyDown(e: {
  key: string
  ctrlKey: boolean
  metaKey: boolean
  nativeEvent?: { isComposing?: boolean }
  isComposing?: boolean
}): boolean {
  if (e.key !== 'Enter') return false
  const composing = e.isComposing || e.nativeEvent?.isComposing
  if (composing) return false
  return e.ctrlKey || e.metaKey
}

/**
 * 無効回答の案内・打ち切りメッセージを見分ける目印。
 *
 * Backend/internal/services/chat/chat_answer_validator.go の
 * validationMarkers と同じ文字列。片方だけ変えると、画面側が案内文を
 * 「直近の質問」として拾い、選択肢の復元が壊れる。
 *
 * 旧文言も残す。既存セッションの DB には旧文言のまま保存されている。
 */
export const VALIDATION_FEEDBACK_MARKERS = [
  '質問に沿った内容でもう一度お願いします',
  'このチャットを終了しました',
  // 「その他」を記号だけで選んだときの案内。質問は変わらないので選択肢を残す。
  // 短くすると通常の質問と衝突し、その質問が案内として読み飛ばされるので文ごと見る
  '「その他」を選んだときは、内容も書いて送ってください',
  // 旧文言（2026-10 以前に保存されたもの）
  '書かれた内容にはお答えできません',
  '質問と関係のない内容が3回続いた',
] as const

/** 打ち切りの目印だけを見る（案内と打ち切りで表示を変えるため） */
export const VALIDATION_TERMINATION_MARKERS = [
  'このチャットを終了しました',
  // 旧文言
  '質問と関係のない内容が3回続いた',
  'チャットを終了させていただきます',
] as const

/** 打ち切りメッセージか */
export function isValidationTerminationMessage(content: string): boolean {
  const trimmed = content.trim()
  if (!trimmed) return false
  return VALIDATION_TERMINATION_MARKERS.some((marker) => trimmed.includes(marker))
}

/** 無効回答の案内・打ち切りメッセージか（選択肢抽出の対象外） */
export function isValidationFeedbackMessage(content: string): boolean {
  const trimmed = content.trim()
  if (!trimmed) return false
  return VALIDATION_FEEDBACK_MARKERS.some((marker) => trimmed.includes(marker))
}

/** 警告を飛ばして直近のアシスタント質問メッセージを返す */
export function findLastAssistantQuestionMessage<T extends { role: string; content: string }>(
  messages: T[],
): T | undefined {
  for (let i = messages.length - 1; i >= 0; i--) {
    const msg = messages[i]
    if (msg.role !== 'assistant') continue
    if (isValidationFeedbackMessage(msg.content)) continue
    return msg
  }
  return undefined
}



/**
 * メッセージ1件の読み上げ名。
 *
 * 支援技術には発言者と時刻の手がかりが一切無かった。
 * 左右の位置と色でしか区別しておらず、アイコンも代替テキストを持っていなかったため、
 * アイコンがあった頃から誰の発言かは伝わっていない。
 *
 * 画面には出さず名前としてだけ渡す。15問の短いやり取りに時刻を並べると
 * 本文より目立ってしまい、読む順番を乱す。
 */
export function messageAccessibleLabel(role: 'user' | 'assistant', at: Date): string {
  const who = role === 'user' ? 'あなた' : 'エージェント'
  if (Number.isNaN(at.getTime())) return who
  const time = `${at.getHours()}時${String(at.getMinutes()).padStart(2, '0')}分`
  return `${who}、${time}`
}

/**
 * 履歴1件の最小形。lib/api の ChatHistory から表示に使う分だけ取る。
 * utils を API 型に結びつけないため構造で受ける。
 */
type ChatHistoryEntry = {
  id: number | string
  role: 'user' | 'assistant'
  content: string
  created_at: string
}

/**
 * API の履歴を表示用メッセージへ移す。
 *
 * 0件のときは空配列を返し、挨拶は入れない。履歴の有無で
 * Loading と初回表示を切り替えるのは呼び出し側の責務。
 */
export function historyToMessages(history: ChatHistoryEntry[] | null | undefined): Message[] {
  if (!history || history.length === 0) return []
  return history.map((msg) => ({
    id: String(msg.id),
    role: msg.role,
    content: msg.content,
    timestamp: new Date(msg.created_at),
  }))
}

/**
 * 分析完了の案内を見分ける目印。
 *
 * 履歴の最後がこれなら、復元した時点で完了扱いにする。
 * 文字列一致で見るのは、履歴APIが完了フラグを返さないため。
 */
export const HISTORY_COMPLETION_MARKERS = [
  '分析が完了しました',
  '全てのフェーズが完了',
  // 旧文言（SOCAIAGENT-1012 で「最適」をやめる前の完了の案内）。過去の履歴を完了扱いにするため残す
  '最適な企業をマッチング',
] as const

/**
 * 診断完了の案内（SOCAIAGENT-1012。バックエンドの chatCompletionMessage と同じ文）。
 * 推薦は AI の推定なので「最適」と断定しない。先頭の「分析が完了しました」は完了の目印なので変えない。
 */
export const CHAT_COMPLETION_MESSAGE =
  '分析が完了しました。回答と希望条件に近い企業を選びました。「結果を見る」から詳細を確認できます。'

/** 分析完了の案内か */
export function isHistoryCompletionMessage(content: string | undefined | null): boolean {
  if (!content) return false
  return HISTORY_COMPLETION_MARKERS.some((marker) => content.includes(marker))
}

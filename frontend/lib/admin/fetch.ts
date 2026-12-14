/**
 * 管理画面クライアント側の fetch + JSON パース。
 *
 * 管理画面の各ハンドラは `fetch` を素で呼んでおり、通信断で reject すると
 * `setLoading(false)` に到達せずボタンが disabled のまま固着していた (#1066)。
 * 失敗を必ず「日本語メッセージを持つ例外」に正規化して throw することで、
 * 呼び出し側は try/catch/finally だけで済むようにする。
 *
 * 状態管理は既存流儀のまま各コンポーネントの useState + <ErrorAlert /> に任せる。
 */
import { fetchAndReadWithTimeout, FetchTimeoutError, LIST_FETCH_TIMEOUT_MS } from '../fetch-timeout'
import { UserFacingApiError, looksLikeHtml, userFacingApiMessage } from '../user-facing-error'

/** 原因を特定できない例外に出す既定文言。英語の生メッセージを画面に出さないため */
const UNKNOWN_ERROR_MESSAGE = '通信エラーが発生しました。しばらくしてから再試行してください。'

/** サーバーが返した JSON から表示可能なエラー文言を取り出す。無ければ空文字列 */
function serverErrorMessage(raw: string): string {
  if (!raw.trim() || looksLikeHtml(raw)) return ''
  try {
    const parsed: unknown = JSON.parse(raw)
    if (parsed && typeof parsed === 'object') {
      const { error, message } = parsed as { error?: unknown; message?: unknown }
      for (const value of [error, message]) {
        if (typeof value === 'string' && value.trim() && !looksLikeHtml(value)) return value
      }
    }
  } catch {
    // JSON でないボディは表示に使わない（ALB の HTML 等が混ざるため）
  }
  return ''
}

/** adminFetchJson が投げる失敗。表示文言のうちサーバーが返した部分を持つ（fallback で埋めた場合は空） */
class AdminApiError extends UserFacingApiError {
  constructor(message: string, status: number, readonly serverMessage: string) {
    super(message, status)
  }
}

function adminResponseError(status: number, raw: string, fallbackMessage: string): AdminApiError {
  const gatewayLike = looksLikeHtml(raw) || status === 502 || status === 503 || status === 504
  const serverMessage = gatewayLike ? '' : serverErrorMessage(raw)
  const message = gatewayLike ? userFacingApiMessage(status, raw) : serverMessage || fallbackMessage
  return new AdminApiError(message, status, serverMessage)
}

/** 成功時の本文を消費せず、管理APIの失敗だけを表示用のエラーに変換する。 */
export async function assertAdminResponseOk(response: Response, fallbackMessage: string): Promise<void> {
  if (!response.ok) {
    throw adminResponseError(response.status, await response.text(), fallbackMessage)
  }
}

/**
 * 管理APIを呼び出して JSON を返す。失敗時は必ず throw する。
 *
 * `fallbackMessage` はサーバーがエラー文言を返さなかった場合の表示文言
 * （例: '権限更新に失敗しました'）。502/503/504 や HTML エラーページの場合は
 * fallback より優先してゲートウェイ向けの文言を出す。
 * `timeoutMs` を省くと一覧系と同じ LIST_FETCH_TIMEOUT_MS（15秒）。保存など時間のかかる書き込みは長めに渡す。
 */
export async function adminFetchJson<T>(
  input: RequestInfo | URL,
  init: RequestInit | undefined,
  fallbackMessage: string,
  timeoutMs?: number,
): Promise<T> {
  // 本文の受信まで期限を効かせる（ヘッダー後に止まると保存ボタンが固着するため）。
  // res.json() は ALB/nginx の HTML エラーページで throw するため text で受ける
  const { res, raw } = await fetchAndReadWithTimeout(
    input, init, timeoutMs ?? LIST_FETCH_TIMEOUT_MS,
    async (r) => ({ res: r, raw: await r.text() }),
  )

  if (!res.ok) {
    throw adminResponseError(res.status, raw, fallbackMessage)
  }

  if (!raw.trim()) return undefined as T
  try {
    return JSON.parse(raw) as T
  } catch {
    throw new UserFacingApiError(fallbackMessage, res.status)
  }
}

/** toAdminErrorMessage の表示文言の差し替え */
export type AdminErrorMessageOptions = {
  /** 原因を特定できない例外（通信断・予期しない例外）に出す文言。既定は「通信エラーが発生しました…」 */
  fallback?: string
  /**
   * ステータス別に差し替える文言。サーバーの文言が英語（または空）のときだけ使う。
   * 403 のサーバー文言は英語のことがあるため、権限不足と分かる文言に揃えるのに使う（SOCAIAGENT-927 / SOCAIAGENT-928）。
   * サーバーが日本語で理由を返したとき（例: 管理者トークンの期限切れ）はそちらを優先する。
   */
  byStatus?: Partial<Record<number, string>>
}

/** ひらがな・カタカナ・漢字を含むか。サーバー文言が利用者向けの日本語かどうかの判定に使う */
const JAPANESE_TEXT = /[\u3040-\u30ff\u3400-\u9fff]/

/**
 * catch 節で受けた値を、そのまま画面に出せる日本語メッセージへ変換する。
 * UserFacingApiError / FetchTimeoutError は日本語文言を持っているのでそのまま使う
 * （UserFacingApiError は文言が日本語でなく、`byStatus` に該当ステータスがあればそちらを使う）。
 */
export function toAdminErrorMessage(error: unknown, opts: AdminErrorMessageOptions = {}): string {
  if (error instanceof UserFacingApiError) {
    // fallback で埋めた文言は日本語でも「サーバーの理由」ではないので、byStatus を優先させる
    const serverMessage = error instanceof AdminApiError ? error.serverMessage : error.message
    if (JAPANESE_TEXT.test(serverMessage)) return error.message
    return opts.byStatus?.[error.status] ?? error.message
  }
  if (error instanceof FetchTimeoutError) return error.message
  return opts.fallback ?? UNKNOWN_ERROR_MESSAGE
}

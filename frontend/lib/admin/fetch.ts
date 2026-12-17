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
import { GATEWAY_USER_MESSAGE, UserFacingApiError, isGatewayStatus, looksLikeHtml, userFacingApiMessage } from '../user-facing-error'

/** 原因を特定できない例外に出す既定文言。英語の生メッセージを画面に出さないため */
const UNKNOWN_ERROR_MESSAGE = '通信エラーが発生しました。しばらくしてから再試行してください。'

const JAPANESE_TEXT = /[\u3040-\u30ff\u3400-\u9fff]/

/** サーバーが返した JSON から error、message の順で文言を取り出す。 */
function serverErrorMessages(raw: string): string[] {
  try {
    const parsed: unknown = JSON.parse(raw)
    if (parsed && typeof parsed === 'object') {
      const { error, message } = parsed as { error?: unknown; message?: unknown }
      return [error, message].filter((value): value is string => typeof value === 'string' && Boolean(value.trim()))
    }
  } catch {
    // JSON でないボディは表示に使わない（ALB の HTML 等が混ざるため）
  }
  return []
}

/** adminFetchJson が投げる失敗。表示文言のうちサーバーが返した部分を持つ（fallback で埋めた場合は空） */
class AdminApiError extends UserFacingApiError {
  constructor(
    message: string,
    status: number,
    readonly serverMessage = '',
    readonly html = false,
    readonly japaneseServerMessage?: string,
  ) {
    super(message, status)
  }
}

function adminResponseError(status: number, raw: string, fallbackMessage: string, contentType: string): AdminApiError {
  if (contentType.split(';', 1)[0].trim().toLowerCase() === 'text/html' || looksLikeHtml(raw)) {
    return new AdminApiError(GATEWAY_USER_MESSAGE, status, '', true)
  }
  const messages = serverErrorMessages(raw)
  // BFF は上流の非 JSON 応答を error フィールドに包むことがある。
  if (messages.some(looksLikeHtml)) {
    return new AdminApiError(GATEWAY_USER_MESSAGE, status, '', true)
  }
  if (isGatewayStatus(status)) return new AdminApiError(GATEWAY_USER_MESSAGE, status)
  if (status >= 500) return new AdminApiError(fallbackMessage, status)
  const japaneseMessage = messages.find((message) => JAPANESE_TEXT.test(message))
  const serverMessage = (status === 403 ? japaneseMessage : undefined) ?? messages[0] ?? ''
  return new AdminApiError(serverMessage || fallbackMessage, status, serverMessage, false, japaneseMessage)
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
    throw adminResponseError(res.status, raw, fallbackMessage, res.headers?.get('content-type') ?? '')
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
  /** 4xxでは再ログイン案内や日本語の理由・既定文言を選ぶ（SOCAIAGENT-914）。 */
  localizeClientErrors?: boolean
}

export function adminPermissionErrorOptions(fallback: string, reason: string): AdminErrorMessageOptions {
  return { fallback, byStatus: { 403: `${reason}担当の管理者に確認してください。` }, localizeClientErrors: true }
}

/**
 * catch 節で受けた値を、そのまま画面に出せる日本語メッセージへ変換する。
 * localizeClientErrors を指定した画面では、4xx を再ログイン案内、日本語の理由、既定文言に変換する。
 */
export function toAdminErrorMessage(error: unknown, opts: AdminErrorMessageOptions = {}): string {
  if (error instanceof UserFacingApiError) {
    if (error instanceof AdminApiError && error.html) return GATEWAY_USER_MESSAGE
    if (error.status >= 500) {
      return opts.byStatus?.[error.status] ?? (error.gateway
        ? GATEWAY_USER_MESSAGE
        : opts.fallback ?? (error instanceof AdminApiError ? error.message : UNKNOWN_ERROR_MESSAGE))
    }
    const localizeClientError = opts.localizeClientErrors && error.status >= 400
    if (localizeClientError && error.status === 401) return userFacingApiMessage(error.status)
    // fallback で埋めた文言は日本語でも「サーバーの理由」ではないので、byStatus を優先させる
    let serverMessage = error instanceof AdminApiError ? error.serverMessage : error.message
    if (localizeClientError && error instanceof AdminApiError) serverMessage = error.japaneseServerMessage ?? ''
    if (JAPANESE_TEXT.test(serverMessage)) return serverMessage
    return opts.byStatus?.[error.status] ?? (localizeClientError ? opts.fallback ?? UNKNOWN_ERROR_MESSAGE : error.message)
  }
  if (error instanceof FetchTimeoutError) return error.message
  return opts.fallback ?? UNKNOWN_ERROR_MESSAGE
}

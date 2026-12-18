import type { Breadcrumb, ErrorEvent, EventHint, init } from '@sentry/nextjs'

/** beforeSendSpan が受け取る span（StreamedSpanJSON）。@sentry/nextjs が型を export していないため init から取り出す */
export type SentrySpan = Parameters<NonNullable<NonNullable<Parameters<typeof init>[0]>['beforeSendSpan']>>[0]

const SENSITIVE_HEADERS = new Set([
  'authorization',
  'cookie',
  'x-admin-token',
  'x-user-token',
  'x-company-user-token',
  'x-internal-token',
  // CloudFront が本番の全リクエストへ必ず付ける経路証明トークン(#1407)。
  // 漏れると ALB 直叩きで CloudFront 経由と誤認させ、詐称XFFを署名させられる。
  'x-origin-token',
  // httpContextIntegration が必ず載せる。遷移元のクエリ（＝トークン）が入る
  'referer',
])

/**
 * URL からクエリ文字列とフラグメントを落とす。
 *
 * クエリにワンタイムトークンやユーザー情報を載せている画面が実在する:
 *   /verify-email?token=...            メール認証トークン
 *   /company-portal/setup?token=...    企業担当者の招待トークン
 *   /auth/callback?code=...            OAuth 完了時の短命コード
 * これらのページでJSエラーが1件起きるだけで、そのまま Sentry へ送られてしまう。
 */
function stripUrlSecrets(url: string): string {
  const cut = url.search(/[?#]/)
  return cut === -1 ? url : url.slice(0, cut)
}

/**
 * Sentry 送信前に認証ヘッダー・Cookie・ボディ・URLのクエリを落とす（#619 / #1185）。
 * 履歴書・チャット本文などの個人情報混入を防ぐ。
 */
export function scrubSentryEvent(event: ErrorEvent, _hint?: EventHint): ErrorEvent | null {
  if (event.request) {
    delete event.request.data
    delete event.request.cookies
    if (event.request.headers) {
      for (const key of Object.keys(event.request.headers)) {
        // Referer にも遷移元のクエリ（＝トークン）が載る
        if (SENSITIVE_HEADERS.has(key.toLowerCase())) {
          delete event.request.headers[key]
        }
      }
    }
    if (event.request.query_string) {
      event.request.query_string = ''
    }
    // httpContextIntegration が window.location.href をそのまま入れるため、
    // query_string を空にするだけでは足りない。
    if (typeof event.request.url === 'string') {
      event.request.url = stripUrlSecrets(event.request.url)
    }
  }
  return event
}

/**
 * パンくず（fetch / navigation / console）からもクエリを落とす。
 * パンくずは beforeSend の対象外なので、ここで潰さないと素通りする。
 */
export function scrubSentryBreadcrumb(breadcrumb: Breadcrumb): Breadcrumb | null {
  if (typeof breadcrumb.data?.url === 'string') {
    breadcrumb.data.url = stripUrlSecrets(breadcrumb.data.url)
  }
  if (typeof breadcrumb.data?.from === 'string') {
    breadcrumb.data.from = stripUrlSecrets(breadcrumb.data.from)
  }
  if (typeof breadcrumb.data?.to === 'string') {
    breadcrumb.data.to = stripUrlSecrets(breadcrumb.data.to)
  }
  // console のパンくずは引数をそのまま持つ。何が載るか読めないので丸ごと落とす。
  if (breadcrumb.category === 'console') return null
  return breadcrumb
}

/** URL を持つ span 属性。クエリとフラグメントを落とす */
const SPAN_URL_ATTRIBUTES = ['url.full', 'http.url', 'url', 'http.target', 'next.route.url']
/** クエリ・フラグメントそのものを持つ span 属性。丸ごと落とす */
const SPAN_QUERY_ATTRIBUTES = ['url.query', 'http.query', 'url.fragment', 'http.fragment']

/**
 * トレースの span からクエリを落とす。span は beforeSend の対象外なので、ここで潰さないと素通りする。
 * fetch・ページ遷移の span は名前と属性に URL をそのまま持つ（/verify-email?token=... など）。
 */
export function scrubSentrySpan(span: SentrySpan): SentrySpan {
  span.name = stripUrlSecrets(span.name)
  for (const key of SPAN_URL_ATTRIBUTES) {
    const value = span.attributes[key]
    if (typeof value === 'string') span.attributes[key] = stripUrlSecrets(value)
  }
  for (const key of SPAN_QUERY_ATTRIBUTES) delete span.attributes[key]
  return span
}

/** 全件送ると Sentry の無料枠をすぐ使い切るため、未設定時は1割にとどめる */
const DEFAULT_TRACES_SAMPLE_RATE = 0.1

/** SENTRY_TRACES_SAMPLE_RATE（0〜1）を読む。読めない値・範囲外は既定値にする */
export function tracesSampleRateFrom(raw: string | undefined): number {
  const v = raw?.trim()
  if (!v) return DEFAULT_TRACES_SAMPLE_RATE
  const rate = Number(v)
  return Number.isFinite(rate) && rate >= 0 && rate <= 1 ? rate : DEFAULT_TRACES_SAMPLE_RATE
}

export function sentrySharedOptions() {
  const dsn =
    process.env.SENTRY_DSN?.trim() ||
    process.env.NEXT_PUBLIC_SENTRY_DSN?.trim() ||
    ''
  if (!dsn) return null

  return {
    dsn,
    // NEXT_PUBLIC_ が無いとクライアント側では undefined になり、
    // staging と production のイベントが Sentry 上で区別できない。
    environment:
      process.env.APP_ENV ||
      process.env.NEXT_PUBLIC_APP_ENV ||
      process.env.NODE_ENV ||
      'development',
    release: process.env.SENTRY_RELEASE || process.env.NEXT_PUBLIC_SENTRY_RELEASE || undefined,
    // v11 で sendDefaultPii は廃止され、dataCollection を省くと既定で
    // ユーザー情報・Cookie・リクエスト本文・IP・DBクエリまで集める。
    // 学生の個人情報を扱うため、v10 の既定（収集しない）に固定する。
    dataCollection: {
      userInfo: false,
      cookies: false,
      httpHeaders: {
        request: { deny: ['forwarded', '-ip', 'remote-', 'via', '-user'] },
        response: { deny: ['forwarded', '-ip', 'remote-', 'via', '-user'] },
      },
      httpBodies: [],
      urlQueryParams: { deny: ['forwarded', '-ip', 'remote-', 'via', '-user'] },
      genAI: { inputs: false, outputs: false },
      databaseQueryData: false,
      queues: false,
      graphQL: { document: false, variables: false },
    },
    // トレース（性能の計測）。Sentry の Performance / Insights / Web Vitals 画面はこれが無いと空になる。
    // ブラウザ側は NEXT_PUBLIC_ を付けないと値が届かない（ビルド時に埋め込まれる）。
    // 0 のときは未設定にしてトレース自体を止める。0 を渡すと、上流（サーバー）が sampled と判断した
    // ページでは親の判断が優先され、ブラウザでも送られてしまう。
    tracesSampleRate:
      tracesSampleRateFrom(
        process.env.SENTRY_TRACES_SAMPLE_RATE || process.env.NEXT_PUBLIC_SENTRY_TRACES_SAMPLE_RATE,
      ) || undefined,
    // ALB のヘルスチェック（/api/healthz・/edge-healthz）は数秒おきに来るので送らない
    ignoreSpans: [/healthz/],
    beforeSendSpan: scrubSentrySpan,
    beforeSend: scrubSentryEvent,
    beforeBreadcrumb: scrubSentryBreadcrumb,
  }
}

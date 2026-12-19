import { readdirSync } from 'node:fs'
import { join } from 'node:path'
import type { NextConfig } from 'next'

const isDev = process.env.NODE_ENV === 'development'

// クライアントから直接叩くバックエンドのオリジン(headers()はリクエスト時に実行されるため
// ビルド時焼き込み不要、コンテナのランタイム環境変数をそのまま読める)
const backendOrigin = process.env.NEXT_PUBLIC_BACKEND_URL || process.env.BACKEND_URL || ''
// 面接録画をブラウザから直接 PUT する S3 バケットのオリジン（SOCAIAGENT-830）。
// `https://<bucket>.s3.ap-northeast-1.amazonaws.com` を1つだけ許可する。
// S3 全体（*.s3.…amazonaws.com）を許可すると、どのバケットへも送れてしまうため。未設定なら足さない。
const videoUploadOrigin = process.env.NEXT_PUBLIC_VIDEO_UPLOAD_ORIGIN || ''
const videoUploadSrc = videoUploadOrigin ? ` ${videoUploadOrigin}` : ''

/**
 * Content-Security-Policy を組み立てる。
 *
 * `wasm` を true にすると `script-src` に `'wasm-unsafe-eval'` を足す。Live2D の
 * Cubism Core は `WebAssembly.instantiateStreaming` を呼ぶので、この許可が無いと
 * CSPにWebAssemblyのコンパイルを拒否され、面接官の初期化が失敗する（資産を正しく
 * 配送していても Avatar2D に落ちる）。開発モードは既存の `'unsafe-eval'` で動いて
 * しまうため、本番だけで踏む。`'wasm-unsafe-eval'` が許すのはWebAssemblyの
 * コンパイルだけで、JavaScriptの eval() は許可しない。
 */
function cspValue({ wasm }: { wasm: boolean }): string {
  // 開発モードのバンドラ（Turbopack）が eval() を使うため 'unsafe-eval' が必要
  const scriptSrc = isDev
    ? "script-src 'self' 'unsafe-inline' 'unsafe-eval' https://va.vercel-scripts.com"
    : `script-src 'self' 'unsafe-inline'${wasm ? " 'wasm-unsafe-eval'" : ''} https://va.vercel-scripts.com`
  return [
    "default-src 'self'",
    scriptSrc,
    "style-src 'self' 'unsafe-inline' https://fonts.googleapis.com",
    "font-src 'self' https://fonts.gstatic.com",
    "img-src 'self' data: https:",
    // blob: URL の音声/動画再生を許可（AI面接の TTS は blob: 経由で再生。connect-src の blob: では不足）
    // 録画の再生は同じバケットの署名付き URL を <video> に入れるので、そのバケットも許可する（SOCAIAGENT-842）
    // 変数を設定していない環境では許可が入らず、録画は再生できない（直接アップロードと同じ変数で有効になる）
    `media-src 'self' blob:${videoUploadSrc}`,
    // 開発モードの HMR の WebSocket 接続を許可
    isDev
      ? `connect-src 'self' blob: http://localhost:* https://*.sentry.io ws://localhost:* wss://localhost:*${videoUploadSrc}`
      : `connect-src 'self' blob: https://*.sentry.io${backendOrigin ? ` ${backendOrigin}` : ''}${videoUploadSrc}`,
    "frame-ancestors 'none'",
    // <base> の差し替え・外部へのフォーム送信・プラグイン埋め込みを止める（いずれも使っていない）
    "base-uri 'self'",
    "form-action 'self'",
    "object-src 'none'",
  ].join('; ')
}

const securityHeaders = [
  { key: 'Content-Security-Policy', value: cspValue({ wasm: false }) },
  { key: 'X-Frame-Options', value: 'DENY' },
  { key: 'X-Content-Type-Options', value: 'nosniff' },
  { key: 'Referrer-Policy', value: 'strict-origin-when-cross-origin' },
  { key: 'Permissions-Policy', value: 'camera=(), microphone=(), geolocation=()' },
  // 本番だけ付ける。開発の http://localhost に付くと、ブラウザがそのオリジンを HTTPS へ固定する。
  // max-age は Backend の HSTS と同じ 2 年。preload は外すと戻せないので付けない。
  ...(!isDev
    ? [{ key: 'Strict-Transport-Security', value: 'max-age=63072000; includeSubDomains' }]
    : []),
]

// 面接ページはカメラ・マイクへのアクセスが必要なため Permissions-Policy を上書き
const interviewPermissionsHeader = {
  key: 'Permissions-Policy',
  value: 'camera=(self), microphone=(self), geolocation=()',
}

// Live2D(Cubism Core)のWebAssemblyを使うのは面接ページだけなので、許可もここに限る
const interviewCspHeader = {
  key: 'Content-Security-Policy',
  value: cspValue({ wasm: true }),
}

// Sentry にはリクエストのパスを渡さず、ビルド時に確定したルート名だけを送る。
const sentryRoutes = readdirSync(join(__dirname, 'app'), { encoding: 'utf8', recursive: true })
  .map((file) => file.replaceAll('\\', '/'))
  .filter((file) => /(?:^|\/)(?:page|route)\.[jt]sx?$/.test(file))
  .map((file) => '/' + file.split('/').slice(0, -1)
    .filter((segment) => !segment.startsWith('(')).join('/'))

const nextConfig: NextConfig = {
  reactStrictMode: true,
  env: { NEXT_PUBLIC_SENTRY_ROUTES: sentryRoutes.sort().join('\n') },
  experimental: {
    // ミドルウェア（middleware.ts）は全パスに掛かり、通る本文を既定 10MB で切り詰める。
    // 切り詰められた multipart は Backend で壊れたフォームになり 400 になる（SOCAIAGENT-844）。
    // 履歴書の上限（Backend の BodyLimit 32M）に揃える。録画（最大 500MB）は、
    // NEXT_PUBLIC_VIDEO_UPLOAD_ORIGIN を設定した環境ではここを通さず S3 へ直接送る（未設定の旧経路は 32MB で切られる）
    proxyClientMaxBodySize: '32mb',
  },
  // zod v4 は ESM-first ("type":"module") のため Webpack が解決できない場合がある
  transpilePackages: ['zod'],
  // MUI emotion CSS-in-JS のSSR対応
  compiler: {
    emotion: true,
    // 本番ビルドのみ console.log 等を除去（error/warn は残す）。開発時は従来どおり全て出力する
    removeConsole: isDev ? false : { exclude: ['error', 'warn'] },
  },
  async headers() {
    return [
      {
        source: '/(.*)',
        headers: securityHeaders,
      },
      {
        // Live2D の資産（Core・モデル・テクスチャ）はデプロイ時にしか変わらない。
        // 既定の max-age=0 だと面接のたびに全部を問い合わせ直すので、1日はキャッシュさせる。
        source: '/live2d/:path*',
        headers: [{ key: 'Cache-Control', value: 'public, max-age=86400, stale-while-revalidate=604800' }],
      },
      {
        // 面接ページのみカメラ・マイクを許可（他ページは securityHeaders で引き続き禁止）
        source: '/interview(.*)',
        headers: [
          ...securityHeaders.filter(
            (h) => h.key !== 'Permissions-Policy' && h.key !== 'Content-Security-Policy',
          ),
          interviewPermissionsHeader,
          interviewCspHeader,
        ],
      },
    ]
  },
}

export default nextConfig

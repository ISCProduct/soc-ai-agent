// ブラウザ側の Sentry 初期化（#1185 / SOCAIAGENT-1022）。Next.js がページの JS より先に読み込む。
// 以前は layout のクライアントコンポーネントから初期化していたため、ハイドレーションまで計測が始まらず、
// App Router の画面遷移も計測されなかった。DSN 未設定時は lib/sentry 側で null を返し、初期化しない。
//
// Sentry.init は別ファイルを import して呼ばず、ここに直接書く。withSentryConfig はルート表
// (_sentryRouteManifest) をこのファイルの本文の先頭に注入するが、import は本文より先に評価されるため、
// import 先で初期化するとルート表が入る前に pageload が始まり、名前が "Pageload" のままになる。
import * as Sentry from '@sentry/nextjs'
import { sentrySharedOptions } from './lib/sentry'

const opts = sentrySharedOptions()
if (opts) {
  Sentry.init(opts)
}

// App Router の画面遷移を navigation span として記録する
export const onRouterTransitionStart = Sentry.captureRouterTransitionStart

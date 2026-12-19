import * as Sentry from '@sentry/nextjs'
import { sentrySharedOptions } from './lib/sentry'

const opts = sentrySharedOptions('browser')
if (opts) {
  Sentry.init({
    ...opts,
    // テナントのホスト名を外部へ渡さないよう、同一オリジンの API を経由させる。
    tunnel: '/api/sentry',
    transportOptions: { fetchOptions: { credentials: 'omit', referrerPolicy: 'no-referrer' } },
  })
}

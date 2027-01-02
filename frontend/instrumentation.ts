import * as Sentry from '@sentry/nextjs'
import { installBffToken } from '@/lib/bff-fetch'

export async function register() {
  if (process.env.NEXT_RUNTIME === 'nodejs') {
    await import('./sentry.server.config')
  }
  if (process.env.NEXT_RUNTIME === 'edge') {
    await import('./sentry.edge.config')
  }
  installBffToken()
}

export const onRequestError = Sentry.captureRequestError

import { randomUUID } from 'node:crypto'
import { existsSync } from 'node:fs'
import { join } from 'node:path'
import { handleTunnelRequest } from '@sentry/nextjs'
import type { ErrorEvent } from '@sentry/nextjs'
import { sentrySharedOptions } from '@/lib/sentry'

const MAX_ENVELOPE_BYTES = 64 * 1024
const buildDir = process.env.NODE_ENV === 'development' ? '.next/dev' : '.next'
const options = sentrySharedOptions('browser')

export async function POST(request: Request): Promise<Response> {
  if (!options?.enabled) return new Response(null, { status: 404 })

  const size = Number(request.headers.get('content-length'))
  if (!Number.isSafeInteger(size) || size <= 0) return new Response(null, { status: 411 })
  if (size > MAX_ENVELOPE_BYTES) return new Response(null, { status: 413 })

  let event: ErrorEvent | null
  try {
    const lines = (await request.text()).trimEnd().split('\n')
    // SDK が送るエラーイベント1件だけを受け付け、添付や別のアイテムは転送しない。
    if (lines.length !== 3) return new Response(null, { status: 400 })
    const item: unknown = JSON.parse(lines[1])
    if (!item || typeof item !== 'object' || !('type' in item) || item.type !== 'event') {
      return new Response(null, { status: 400 })
    }
    const payload: unknown = JSON.parse(lines[2])
    if (!payload || typeof payload !== 'object' || Array.isArray(payload)) return new Response(null, { status: 400 })
    event = options.beforeSend({ ...(payload as ErrorEvent), type: undefined })
  } catch {
    return new Response(null, { status: 400 })
  }
  if (!event) return new Response(null, { status: 400 })

  for (const exception of event.exception?.values ?? []) {
    // 許可形に合う文字列でも、現在のビルドで実際に配信しているファイル以外は送らない。
    const frames = exception.stacktrace?.frames?.filter(({ filename }) => (
      filename?.startsWith('/_next/static/chunks/') && existsSync(join(buildDir, filename.slice('/_next/'.length)))
    ))
    exception.stacktrace = frames?.length ? { frames } : undefined
  }
  event.event_id = randomUUID().replaceAll('-', '')
  event.timestamp = Date.now() / 1000

  // 送信先と HTTP ヘッダーはサーバー側で組み立てる。ブラウザのヘッダーは転送しない。
  const body = [
    JSON.stringify({ dsn: options.dsn, event_id: event.event_id }),
    JSON.stringify({ type: 'event' }),
    JSON.stringify(event),
  ].join('\n')
  const upstream = await handleTunnelRequest(new Request('https://local.invalid/api/sentry', {
    method: 'POST',
    headers: {
      'content-type': 'application/x-sentry-envelope',
      'content-length': String(new TextEncoder().encode(body).byteLength),
    },
    body,
  }), { allowedDsns: [options.dsn] })
  const headers = new Headers()
  for (const name of ['retry-after', 'x-sentry-rate-limits']) {
    const value = upstream.headers.get(name)
    if (value !== null) headers.set(name, value)
  }
  await upstream.body?.cancel()
  return new Response(null, { status: upstream.status, headers })
}

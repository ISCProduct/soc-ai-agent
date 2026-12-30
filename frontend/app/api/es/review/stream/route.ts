import { NextRequest } from 'next/server'
import { extractUserAuthHeaders } from '@/lib/api-proxy'

const BACKEND_URL = process.env.BACKEND_URL || 'http://app:8080'

const UPSTREAM_ERROR_MESSAGE = '添削に失敗しました。再試行してください。'

export const dynamic = 'force-dynamic'

export async function POST(request: NextRequest) {
  const body = await request.text()

  let response: Response
  try {
    response = await fetch(`${BACKEND_URL}/api/es/review/stream`, {
      method: 'POST',
      headers: body
        ? { 'Content-Type': 'application/json', ...extractUserAuthHeaders(request) }
        : extractUserAuthHeaders(request),
      body: body || undefined,
      signal: request.signal,
    })
  } catch (err) {
    if (request.signal.aborted) return new Response(null, { status: 499 })
    console.error('es review stream: upstream fetch failed', err instanceof Error ? err.name : 'unknown')
    return new Response(UPSTREAM_ERROR_MESSAGE, { status: 502 })
  }

  if (!response.ok) {
    const text = await response.text().catch(() => '')
    if (response.status >= 500) {
      console.error('es review stream: upstream error', response.status, text.slice(0, 200))
      return new Response(UPSTREAM_ERROR_MESSAGE, { status: 502 })
    }
    return new Response(text, { status: response.status })
  }

  return new Response(response.body, {
    status: response.status,
    headers: {
      'Content-Type': 'text/event-stream',
      'Cache-Control': 'no-cache',
      Connection: 'keep-alive',
      'X-Accel-Buffering': 'no',
    },
  })
}
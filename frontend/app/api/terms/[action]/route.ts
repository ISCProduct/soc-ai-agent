import { NextRequest, NextResponse } from 'next/server'
import { SERVER_BACKEND_URL } from '@/lib/auth/session-cookies'
import { rejectCrossSiteSessionPost } from '@/lib/auth/session-request'
import { termsAuthHeaders } from '@/lib/terms'

type Context = { params: Promise<{ action: string }> }

const maxConsentBodyBytes = 4096

async function readConsentBody(request: NextRequest): Promise<ArrayBuffer | null> {
  if (Number(request.headers.get('content-length')) > maxConsentBodyBytes) return null
  const reader = request.body?.getReader()
  const buffer = new Uint8Array(maxConsentBodyBytes)
  let length = 0
  if (reader) {
    try {
      for (;;) {
        const { done, value } = await reader.read()
        if (done) break
        if (length + value.byteLength > maxConsentBodyBytes) {
          void reader.cancel().catch(() => {})
          return null
        }
        buffer.set(value, length)
        length += value.byteLength
      }
    } finally {
      reader.releaseLock()
    }
  }
  return buffer.buffer.slice(0, length)
}

async function forward(request: NextRequest, action: string) {
  const portal = request.nextUrl.searchParams.get('portal') === 'company' ? 'company' : 'student'
  const headers = action === 'current' || action === 'document'
    ? new Headers()
    : termsAuthHeaders(request.headers, portal)
  if (request.method === 'POST') headers.set('Content-Type', 'application/json')
  try {
    const body = request.method === 'POST' ? await readConsentBody(request) : undefined
    if (body === null) {
      return NextResponse.json({ error: '同意情報が大きすぎます。' }, { status: 413 })
    }
    const response = await fetch(`${SERVER_BACKEND_URL}/api/terms/${action}`, {
      method: request.method,
      headers,
      body,
      signal: AbortSignal.timeout(5_000),
      cache: 'no-store',
    })
    return new NextResponse(response.body, {
      status: response.status,
      headers: { 'Content-Type': 'application/json', 'Cache-Control': 'no-store' },
    })
  } catch {
    return NextResponse.json({ error: '規約情報に接続できませんでした。もう一度お試しください。' }, { status: 503 })
  }
}

export async function GET(request: NextRequest, context: Context) {
  const { action } = await context.params
  if (action !== 'current' && action !== 'document' && action !== 'status') {
    return new NextResponse(null, { status: 404 })
  }
  return forward(request, action)
}

export async function POST(request: NextRequest, context: Context) {
  const { action } = await context.params
  if (action !== 'consent') return new NextResponse(null, { status: 404 })
  return rejectCrossSiteSessionPost(request, 'terms-consent') ?? forward(request, action)
}

import { NextRequest, NextResponse } from 'next/server'
import { SERVER_BACKEND_URL } from '@/lib/auth/session-cookies'
import { rejectCrossSiteSessionPost } from '@/lib/auth/session-request'
import { termsAuthHeaders } from '@/lib/terms'

type Context = { params: Promise<{ action: string }> }

async function forward(request: NextRequest, action: string) {
  const portal = request.nextUrl.searchParams.get('portal') === 'company' ? 'company' : 'student'
  const headers = action === 'current' || action === 'document'
    ? new Headers()
    : termsAuthHeaders(request.headers, portal)
  if (request.method === 'POST') headers.set('Content-Type', 'application/json')
  try {
    const response = await fetch(`${SERVER_BACKEND_URL}/api/terms/${action}`, {
      method: request.method,
      headers,
      body: request.method === 'POST' ? await request.arrayBuffer() : undefined,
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

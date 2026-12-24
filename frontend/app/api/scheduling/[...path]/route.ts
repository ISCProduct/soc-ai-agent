import { NextRequest, NextResponse } from 'next/server'
import { buildProxyNetworkErrorResponse, encodePathSegments, extractUserAuthHeaders } from '@/lib/api-proxy'

const BACKEND_URL = process.env.BACKEND_URL || 'http://app:8080'

export const dynamic = 'force-dynamic'

/**
 * 面接の日程調整（学生。SOCAIAGENT-923）のプロキシ。
 * 学生の認証ヘッダーだけを引き継ぎ、状態コード（404・409 など）と本文はそのまま返す。
 */
async function proxy(request: NextRequest, path: string[]) {
  const encodedPath = encodePathSegments(path)
  if (encodedPath === null) {
    return NextResponse.json({ error: '不正なリクエストです' }, { status: 400 })
  }
  const hasBody = request.method === 'POST'
  try {
    const res = await fetch(`${BACKEND_URL}/api/scheduling/${encodedPath}`, {
      method: request.method,
      headers: {
        ...extractUserAuthHeaders(request),
        ...(hasBody ? { 'Content-Type': 'application/json' } : {}),
      },
      body: hasBody ? await request.text() : undefined,
      cache: 'no-store',
    })
    const text = await res.text()
    return new NextResponse(text || null, {
      status: res.status,
      headers: { 'Content-Type': res.headers.get('Content-Type') || 'application/json', 'Cache-Control': 'no-store' },
    })
  } catch (error) {
    console.error('scheduling proxy error:', error)
    return buildProxyNetworkErrorResponse(error, 'Failed to connect to backend')
  }
}

type RouteContext = { params: Promise<{ path: string[] }> }

export async function GET(request: NextRequest, context: RouteContext) {
  return proxy(request, (await context.params).path)
}

export async function POST(request: NextRequest, context: RouteContext) {
  return proxy(request, (await context.params).path)
}

import { NextRequest, NextResponse } from 'next/server'
import { buildProxyJsonResponse, buildProxyNetworkErrorResponse, extractUserAuthHeaders } from '@/lib/api-proxy'

const BACKEND_URL = process.env.BACKEND_URL || 'http://app:8080'

export const dynamic = 'force-dynamic'

/** Backend のボディ上限（BodyLimit 32M）と next.config の proxyClientMaxBodySize に揃える */
const MAX_BODY_BYTES = 32 * 1024 * 1024

export async function POST(request: NextRequest) {
  // formData() は本文を丸ごと展開する。未ログインや上限超えは読む前に断り、frontend のメモリに載せない（SOCAIAGENT-844）。
  // X-User-Token はミドルウェアが httpOnly Cookie から付け直す値で、クライアントの送った値は消してある
  if (!request.headers.get('X-User-Token')) {
    return NextResponse.json({ error: 'ログインしてください' }, { status: 401 })
  }
  const length = Number(request.headers.get('Content-Length'))
  if (!Number.isFinite(length) || length <= 0 || length > MAX_BODY_BYTES) {
    return NextResponse.json({ error: 'ファイルが大きすぎます（上限 30MB）' }, { status: 413 })
  }
  try {
    const formData = await request.formData()
    const response = await fetch(`${BACKEND_URL}/api/resume/upload`, {
      method: 'POST',
      headers: extractUserAuthHeaders(request),
      body: formData,
    })
    return buildProxyJsonResponse(response)
  } catch (error) {
    console.error('Resume upload proxy error:', error)
    return buildProxyNetworkErrorResponse(error, 'Failed to connect to backend')
  }
}

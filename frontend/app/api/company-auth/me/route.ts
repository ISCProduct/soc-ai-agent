import { NextRequest, NextResponse } from 'next/server'
import { backendUnavailableResponse } from '@/lib/auth/backend-unavailable'

const BACKEND_URL = process.env.BACKEND_URL || 'http://app:8080'

export async function GET(request: NextRequest) {
  try {
    const res = await fetch(`${BACKEND_URL}/api/company-auth/me`, {
      headers: {
        'X-Company-User-ID': request.headers.get('x-company-user-id') || '',
        'X-Company-User-Token': request.headers.get('x-company-user-token') || '',
      },
    })
    const text = await res.text()
    const contentType = res.headers.get('Content-Type') || 'application/json'
    // 成功時は token を画面へ返さない。Backend が古い応答を返しても Cookie だけに残す。
    if (res.ok && contentType.includes('application/json')) {
      try {
        const data: unknown = JSON.parse(text)
        if (data && typeof data === 'object' && !Array.isArray(data)) {
          const body = { ...(data as Record<string, unknown>) }
          delete body.token
          delete body.refresh_token
          return NextResponse.json(body, { status: res.status })
        }
      } catch {
        // 壊れた JSON はそのまま返す
      }
    }
    return new NextResponse(text, {
      status: res.status,
      headers: { 'Content-Type': contentType },
    })
  } catch {
    return backendUnavailableResponse()
  }
}

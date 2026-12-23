import { NextRequest, NextResponse } from 'next/server'
import { extractUserAuthHeaders, termsConsentErrorResponse } from '@/lib/api-proxy'

const BACKEND_URL = process.env.BACKEND_URL || 'http://app:8080'

export const dynamic = 'force-dynamic'

export async function GET(request: NextRequest) {
  const { searchParams } = new URL(request.url)
  const sessionId = searchParams.get('session_id')

  try {
    // 認証ヘッダを渡す。これが無いと /api/user/profile は EchoUserAuth で 401 を返し、
    // 下の !res.ok に落ちて常に空配列になる（履歴書の前後比較と面接のスコア表示が
    // 無言で動かなくなっていた）。
    // session_id 省略時はバックエンドがスコアの書き込み先を選ぶ（面接の前後比較。SOCAIAGENT-744）
    const query = sessionId ? `?session_id=${encodeURIComponent(sessionId)}` : ''
    const res = await fetch(
      `${BACKEND_URL}/api/user/profile${query}`,
      { headers: extractUserAuthHeaders(request) },
    )
    if (!res.ok) {
      if (res.status === 403) {
        const termsError = termsConsentErrorResponse(res.status, await res.text())
        if (termsError) return termsError
      }
      return NextResponse.json({ weight_scores: [] }, { status: 200 })
    }
    const data = await res.json()
    return NextResponse.json({ weight_scores: data.weight_scores ?? [] })
  } catch {
    return NextResponse.json({ weight_scores: [] }, { status: 200 })
  }
}

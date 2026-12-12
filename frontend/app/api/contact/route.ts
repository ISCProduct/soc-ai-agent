import { NextRequest } from 'next/server'
import { buildProxyJsonResponse, buildProxyNetworkErrorResponse, extractUserAuthHeaders } from '@/lib/api-proxy'

const BACKEND_URL = process.env.BACKEND_URL || 'http://app:8080'

export const dynamic = 'force-dynamic'

// お問い合わせ（SOCAIAGENT-895）。未ログインでも送れる。
// ログイン中なら認証ヘッダーを転送し、Backend が user_id を紐づける。
// IP単位の制限を利用者ごとに効かせるため、実クライアントIPも引き継ぐ（extractUserAuthHeaders が付ける）。
export async function POST(request: NextRequest) {
  try {
    const body = await request.text()
    const response = await fetch(`${BACKEND_URL}/api/contact`, {
      method: 'POST',
      headers: { ...extractUserAuthHeaders(request), 'Content-Type': 'application/json' },
      body,
    })
    return buildProxyJsonResponse(response)
  } catch (error) {
    // 本文（名前・メールアドレス・問い合わせ内容）はログに出さない
    console.error('Contact proxy error:', error instanceof Error ? error.message : 'unknown')
    return buildProxyNetworkErrorResponse(error, 'Failed to connect to backend')
  }
}
